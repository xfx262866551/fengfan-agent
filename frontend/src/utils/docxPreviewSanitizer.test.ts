import assert from 'node:assert/strict';
import test from 'node:test';
import {
  isSafeDocxMediaDataUri,
  sanitizeDocxCssDeclarations,
  sanitizeDocxPreviewDom,
  sanitizeDocxStyleText,
  sanitizeDocxXmlSymbols,
} from './docxPreviewSanitizer.ts';

// Minimal valid 1x1 PNG header in base64 (89 50 4E 47 0D 0A 1A 0A ...)
const PNG_B64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
// `<svg onload=alert(1)>` in base64
const SVG_B64 = Buffer.from('<svg onload=alert(1)>').toString('base64');

test('sanitizeDocxStyleText scopes global selectors under .docx-container and blocks sibling escapes & fixed overlay', () => {
  const raw = `
    body { background: red; color: #111; position: fixed; inset: 0; }
    html, :root { font-size: 99px; }
    body ~ .app-shell { display: none; }
    .docx-container + .sibling { display: none; }
    .docx-preview-wrapper p, :is(h1, h2) { margin: 0; line-height: 1.5; }
    button, .app-header { display: none !important; }
    .docx-container table { border-collapse: collapse; }
  `;
  const safe = sanitizeDocxStyleText(raw, '.docx-container');
  assert.match(safe, /\.docx-container\s*\{\s*background:\s*red;\s*color:\s*#111;\s*inset:\s*0\s*\}/);
  assert.doesNotMatch(safe, /position\s*:\s*fixed/i);
  assert.doesNotMatch(safe, /\.app-shell/);
  assert.doesNotMatch(safe, /\.sibling/);
  assert.match(safe, /\.docx-container \.docx-preview-wrapper p,\s*\.docx-container :is\(h1, h2\)/);
  assert.ok(!safe.includes('.docx-container .docx-container'));
  assert.doesNotMatch(safe, /(?:^|\n)\s*(?:body|html|:root|button)\b/);
});

test('sanitizeDocxStyleText blocks unclosed quote+newline escape, CSS hex escapes, and image-set()', () => {
  const raw = `
    .breakout { color: "x\n} body { display: none !important; } .b { content: "" }
    .hexurl { background: \\75 rl("https://evil.example/track"); color: #111; }
    .hexurl2 { background: u\\72l("https://evil.example/track2"); }
    .hexexpr { width: \\65 xpression(alert(1)); }
    .imgset { background-image: image-set("https://evil.example/p.png" 1x); }
    .wimgset { background-image: -webkit-image-set("https://evil.example/p2.png" 1x); }
    .ok { background: url("data:image/png;base64,${PNG_B64}"); }
    @media print { .docx-preview-wrapper { padding: 0; } }
  `;
  const safe = sanitizeDocxStyleText(raw, '.docx-container');
  assert.doesNotMatch(safe, /evil\.example/i);
  assert.doesNotMatch(safe, /image-set/i);
  assert.doesNotMatch(safe, /xpression/i);
  assert.doesNotMatch(safe, /(?:^|\n)\s*body\b/);
  assert.match(safe, /\.docx-container \.hexurl\s*\{\s*color:\s*#111\s*\}/);
  assert.match(safe, new RegExp(`\\.docx-container \\.ok\\s*\\{\\s*background:\\s*url\\("data:image/png;base64,${PNG_B64.replace(/\+/g, '\\+')}"\\)\\s*\\}`));
  assert.match(safe, /@media print\s*\{\s*\.docx-container \.docx-preview-wrapper\s*\{\s*padding:\s*0\s*\}\s*\}/);
});

test('isSafeDocxMediaDataUri allows docx-preview octet-stream raster PNGs while rejecting SVG/HTML payloads', () => {
  assert.equal(isSafeDocxMediaDataUri(`data:image/png;base64,${PNG_B64}`), true);
  assert.equal(isSafeDocxMediaDataUri(`data:application/octet-stream;base64,${PNG_B64}`), true);
  assert.equal(isSafeDocxMediaDataUri(`data:application/octet-stream;base64,${SVG_B64}`), false);
  assert.equal(isSafeDocxMediaDataUri(`data:image/svg+xml;base64,${SVG_B64}`), false);
  assert.equal(isSafeDocxMediaDataUri('https://evil.example/pixel.png'), false);
});

test('sanitizeDocxXmlSymbols strips XSS payloads from <w:sym w:char> before renderAsync', () => {
  const malicious = '<w:r><w:sym w:font="Wingdings" w:char="3c;img src=x onerror=alert(1) x="/></w:r>';
  const safe = sanitizeDocxXmlSymbols(malicious);
  assert.doesNotMatch(safe, /img|onerror|alert/i);
  assert.match(safe, /w:char="[0-9a-fA-F]{1,6}"/);

  const benign = '<w:r><w:sym w:font="Symbol" w:char="F0B7"/></w:r>';
  assert.equal(sanitizeDocxXmlSymbols(benign), benign);
});

test('sanitizeDocxCssDeclarations handles quoted comments and strips dangerous inline properties', () => {
  const safe = sanitizeDocxCssDeclarations(
    'font-weight: bold; position: fixed; background: url(https://evil.example/x); behavior: url(xss.htc); color: #333;',
  );
  assert.equal(safe, 'font-weight: bold; color: #333');
});

test('sanitizeDocxPreviewDom strips srcset, remote SVG <image href>, dangerous attrs and keeps raster octet-stream img src', () => {
  type FakeAttr = { name: string; value: string };
  function makeEl(tagName: string, attrs: Record<string, string>, textContent = '') {
    const map = new Map<string, string>(Object.entries(attrs));
    let removed = false;
    return {
      tagName,
      textContent,
      get removed() { return removed; },
      remove() { removed = true; },
      get attributes(): FakeAttr[] {
        return Array.from(map.entries()).map(([name, value]) => ({ name, value }));
      },
      getAttribute(n: string) { return map.get(n) ?? null; },
      setAttribute(n: string, v: string) { map.set(n, v); },
      removeAttribute(n: string) { map.delete(n); },
    };
  }

  const scriptEl = makeEl('SCRIPT', {});
  const styleEl = makeEl('STYLE', {}, 'body { display: none; } p { color: #222; }');
  const imgEl = makeEl('IMG', {
    src: `data:application/octet-stream;base64,${PNG_B64}`,
    srcset: 'https://evil.example/track.png 1x',
    onerror: 'alert(1)',
  });
  const svgImgEl = makeEl('image', { href: 'https://evil.example/pixel.png' });
  const linkEl = makeEl('a', { href: 'https://example.com/doc', onclick: 'evil()' });
  const badLinkEl = makeEl('a', { href: 'javascript:alert(1)' });

  const all = [scriptEl, styleEl, imgEl, svgImgEl, linkEl, badLinkEl];
  const fakeRoot = {
    querySelectorAll(sel: string) {
      if (sel === 'style') return [styleEl].filter((e) => !e.removed);
      if (sel === '*') return all.filter((e) => !e.removed);
      return [scriptEl];
    },
  } as unknown as HTMLElement;

  sanitizeDocxPreviewDom(fakeRoot, '.docx-container');

  assert.equal(scriptEl.removed, true);
  assert.match(styleEl.textContent, /\.docx-container p\s*\{\s*color:\s*#222\s*\}/);
  assert.equal(imgEl.getAttribute('src'), `data:application/octet-stream;base64,${PNG_B64}`);
  assert.equal(imgEl.getAttribute('srcset'), null);
  assert.equal(imgEl.getAttribute('onerror'), null);
  assert.equal(svgImgEl.getAttribute('href'), null);
  assert.equal(linkEl.getAttribute('onclick'), null);
  assert.equal(linkEl.getAttribute('target'), '_blank');
  assert.equal(linkEl.getAttribute('rel'), 'noopener noreferrer');
  assert.equal(badLinkEl.getAttribute('href'), null);
});
