/**
 * FE-2: Hardened pre-render + DOM & CSS sanitizer for docx-preview@0.3.7 output.
 *
 * Security defenses:
 *   1. Pre-render DOCX XML hardening (`sanitizeDocxBlobBeforeRender`): strips non-hex
 *      payloads from `<w:sym w:char="...">` inside `word/*.xml` so docx-preview@0.3.7's
 *      `span.innerHTML = '&#x' + elem.char + ';'` cannot inject HTML/JS during `renderAsync`.
 *   2. DOM hardening (`sanitizeDocxPreviewDom`): removes active HTML/SVG tags, strips event
 *      handlers & dangerous attrs (`srcset`, `imagesrcset`, `srcdoc`, `formaction`, `action`,
 *      `background`, `ping`, `data`), enforces safe anchor `href` schemes, and restricts media
 *      `src`/`poster`/SVG `<image href>` to verified raster `data:` (including `docx-preview`'s
 *      `data:application/octet-stream;base64,...` verified by raster magic bytes) or `blob:`.
 *   3. CSS hardening (`sanitizeDocxStyleText` / `sanitizeDocxCssDeclarations`): quote+newline
 *      compliant tokenizer (CSS Syntax §4.3.5), CSS escape decoding prior to checks, blocks
 *      `@import`/`@font-face`/`expression()`/`image-set()`/`javascript:`/remote `url()`/
 *      `position: fixed`, and scopes every selector strictly inside `.docx-container` (blocking
 *      sibling escape combinators like `body ~ .host`).
 */

const DANGEROUS_DOCX_TAG_SELECTOR = [
  'script',
  'iframe',
  'object',
  'embed',
  'form',
  'input',
  'textarea',
  'select',
  'button',
  'meta',
  'base',
  'link',
  'noscript',
  'template',
  'use',
  'foreignobject',
  'animate',
  'animatemotion',
  'animatetransform',
  'set',
  'feimage',
].join(', ');

const SAFE_RASTER_DATA_IMAGE_RE =
  /^data:image\/(?:png|jpe?g|gif|webp|avif|bmp);base64,[A-Za-z0-9+/=\s]+$/i;

const OCTET_STREAM_DATA_URI_RE =
  /^data:application\/octet-stream;base64,([A-Za-z0-9+/=\s]+)$/i;

const DANGEROUS_CSS_VALUE_RE =
  /(?:expression\s*\(|javascript\s*:|vbscript\s*:|-moz-binding\s*:|behavior\s*:|@import\b|(?:-webkit-)?image-set\s*\()/i;

const CSS_URL_RE = /url\s*\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*))\s*\)/gi;

const STRIPPED_ATTRS = new Set([
  'srcdoc',
  'formaction',
  'action',
  'srcset',
  'imagesrcset',
  'background',
  'ping',
  'data',
  'xlink:actuate',
]);

function decodeBase64Prefix(b64: string, maxBytes = 16): Uint8Array | null {
  const compact = b64.replace(/\s+/g, '');
  if (!compact) return null;
  // Take a multiple of 4 chars covering at least maxBytes decoded bytes.
  const charsNeeded = Math.ceil(maxBytes / 3) * 4;
  const slice = compact.slice(0, Math.min(compact.length, charsNeeded));
  if (slice.length < 4) return null;
  const padded = slice.padEnd(Math.ceil(slice.length / 4) * 4, '=');
  try {
    if (typeof atob === 'function') {
      const bin = atob(padded);
      const out = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
      return out;
    }
    if (typeof Buffer !== 'undefined') {
      return new Uint8Array(Buffer.from(padded, 'base64'));
    }
  } catch {
    return null;
  }
  return null;
}

function hasRasterImageMagicBytes(bytes: Uint8Array | null): boolean {
  if (!bytes || bytes.length < 4) return false;
  // PNG: 89 50 4E 47 0D 0A 1A 0A
  if (bytes.length >= 8 && bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4e && bytes[3] === 0x47) {
    return true;
  }
  // JPEG: FF D8 FF
  if (bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) {
    return true;
  }
  // GIF87a / GIF89a
  if (bytes.length >= 6 && bytes[0] === 0x47 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x38) {
    return true;
  }
  // WEBP: RIFF....WEBP
  if (
    bytes.length >= 12 &&
    bytes[0] === 0x52 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x46 &&
    bytes[8] === 0x57 && bytes[9] === 0x45 && bytes[10] === 0x42 && bytes[11] === 0x50
  ) {
    return true;
  }
  // BMP: 42 4D
  if (bytes[0] === 0x42 && bytes[1] === 0x4d) {
    return true;
  }
  return false;
}

/**
 * Validate a media URI (`img[src]`, SVG `<image href>`, CSS `url(...)`).
 * Allows raster `data:image/*;base64,...` and `docx-preview`'s `data:application/octet-stream;base64,...`
 * ONLY when decoded magic bytes confirm a raster image (never SVG/HTML).
 */
export function isSafeDocxMediaDataUri(rawUrl: string): boolean {
  const trimmed = rawUrl.trim();
  if (!trimmed) return false;
  if (SAFE_RASTER_DATA_IMAGE_RE.test(trimmed)) return true;
  const octet = OCTET_STREAM_DATA_URI_RE.exec(trimmed);
  if (octet) {
    return hasRasterImageMagicBytes(decodeBase64Prefix(octet[1]));
  }
  return false;
}

/**
 * Strip CSS comments cleanly while respecting quoted strings (and CSS Syntax §4.3.5
 * rule that unescaped newlines immediately terminate strings).
 */
function stripCssComments(css: string): string {
  let out = '';
  let i = 0;
  const len = css.length;
  let quote: string | null = null;
  while (i < len) {
    const ch = css[i];
    if (quote) {
      if (ch === '\n' || ch === '\r' || ch === '\f') {
        quote = null;
        out += ch;
        i++;
        continue;
      }
      if (ch === '\\' && i + 1 < len) {
        out += ch + css[i + 1];
        i += 2;
        continue;
      }
      if (ch === quote) quote = null;
      out += ch;
      i++;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      out += ch;
      i++;
      continue;
    }
    if (ch === '/' && i + 1 < len && css[i + 1] === '*') {
      i += 2;
      while (i + 1 < len && !(css[i] === '*' && css[i + 1] === '/')) i++;
      i = i + 1 < len ? i + 2 : len;
      out += ' ';
      continue;
    }
    out += ch;
    i++;
  }
  return out;
}

/**
 * Decode CSS backslash escapes (e.g. `\75 rl` -> `url`, `\65 xpression` -> `expression`)
 * for security inspection so obfuscated directives cannot bypass regex checks.
 */
function decodeCssEscapesForCheck(input: string): string {
  return input.replace(/\\([0-9a-fA-F]{1,6})\s?|\\([^\r\n\f])/g, (_, hex, lit) => {
    if (hex) {
      const code = parseInt(hex, 16);
      if (code === 0 || code > 0x10ffff) return '\ufffd';
      return String.fromCodePoint(code);
    }
    return lit ?? '';
  });
}

function splitCssDeclarations(raw: string): string[] {
  const parts: string[] = [];
  let start = 0;
  let quote: string | null = null;
  let parenDepth = 0;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (quote) {
      if (ch === '\n' || ch === '\r' || ch === '\f') {
        // CSS Syntax §4.3.5: unescaped newline terminates string token as <bad-string-token>.
        quote = null;
      } else if (ch === '\\') {
        i++;
      } else if (ch === quote) {
        quote = null;
      }
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (ch === '(') {
      parenDepth++;
    } else if (ch === ')' && parenDepth > 0) {
      parenDepth--;
    } else if (ch === ';' && parenDepth === 0) {
      parts.push(raw.slice(start, i));
      start = i + 1;
    }
  }
  if (start < raw.length) {
    parts.push(raw.slice(start));
  }
  return parts;
}

/**
 * Sanitize a CSS declaration list (used for both inline `style=""` and rule bodies).
 */
export function sanitizeDocxCssDeclarations(rawDeclarations: string): string {
  if (!rawDeclarations) return '';
  const cleaned = stripCssComments(rawDeclarations);
  const parts = splitCssDeclarations(cleaned);
  const safeParts: string[] = [];
  for (const part of parts) {
    const trimmed = part.trim();
    if (!trimmed) continue;
    // Reject unbalanced braces or raw control newlines inside a declaration (prevents block breakout).
    if (/[{}\r\n\f]/.test(trimmed)) continue;
    // Reject unclosed quotes inside a single declaration.
    let q: string | null = null;
    for (let i = 0; i < trimmed.length; i++) {
      const ch = trimmed[i];
      if (q) {
        if (ch === '\\') { i++; continue; }
        if (ch === q) q = null;
      } else if (ch === '"' || ch === "'") {
        q = ch;
      }
    }
    if (q !== null) continue;

    const colonIdx = trimmed.indexOf(':');
    if (colonIdx <= 0) continue;

    const decoded = decodeCssEscapesForCheck(trimmed);
    if (DANGEROUS_CSS_VALUE_RE.test(decoded) || DANGEROUS_CSS_VALUE_RE.test(trimmed)) continue;

    const propName = decodeCssEscapesForCheck(trimmed.slice(0, colonIdx)).trim().toLowerCase();
    const propVal = decodeCssEscapesForCheck(trimmed.slice(colonIdx + 1)).trim().toLowerCase();
    // Prevent DOCX styles from overlaying the host viewport via `position: fixed`.
    if (propName === 'position' && /\bfixed\b/.test(propVal)) continue;

    // Inspect decoded text for any `url(` (catches `\75 rl(...)`, `u\72l(...)`, etc.).
    let unsafeUrl = false;
    if (/url\s*\(/i.test(decoded)) {
      if (trimmed.includes('\\')) {
        // Reject any backslash-obfuscated url() outright.
        continue;
      }
      trimmed.replace(CSS_URL_RE, (match, g1, g2, g3) => {
        const candidate = String(g1 ?? g2 ?? g3 ?? '');
        if (!isSafeDocxMediaDataUri(candidate)) {
          unsafeUrl = true;
        }
        return match;
      });
      // Also ensure no malformed `url(` slipped past CSS_URL_RE.
      const strippedUrls = trimmed.replace(CSS_URL_RE, '');
      if (/url\s*\(/i.test(strippedUrls)) {
        unsafeUrl = true;
      }
    }
    if (unsafeUrl) continue;
    safeParts.push(trimmed);
  }
  return safeParts.join('; ');
}

function splitSelectorList(selectorText: string): string[] {
  const out: string[] = [];
  let start = 0;
  let quote: string | null = null;
  let parenDepth = 0;
  let bracketDepth = 0;
  for (let i = 0; i < selectorText.length; i++) {
    const ch = selectorText[i];
    if (quote) {
      if (ch === '\n' || ch === '\r' || ch === '\f') {
        quote = null;
      } else if (ch === '\\') {
        i++;
      } else if (ch === quote) {
        quote = null;
      }
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (ch === '(') {
      parenDepth++;
    } else if (ch === ')' && parenDepth > 0) {
      parenDepth--;
    } else if (ch === '[') {
      bracketDepth++;
    } else if (ch === ']' && bracketDepth > 0) {
      bracketDepth--;
    } else if (ch === ',' && parenDepth === 0 && bracketDepth === 0) {
      out.push(selectorText.slice(start, i));
      start = i + 1;
    }
  }
  if (start < selectorText.length) {
    out.push(selectorText.slice(start));
  }
  return out;
}

function scopeSelectorList(selectorText: string, scopePrefix: string): string {
  const prefix = scopePrefix.trim() || '.docx-container';
  return splitSelectorList(selectorText)
    .map((raw) => raw.trim())
    .filter(Boolean)
    .map((sel) => {
      // Reject unclosed quotes or control chars in selectors.
      if (/[\r\n\f]/.test(sel)) return '';
      // Rewrite document-root selectors to target the container itself, blocking sibling escape combinators.
      if (/^(?:html|body|:root)\b/i.test(sel)) {
        const rest = sel.replace(/^(?:html|body|:root)\b/i, '').trim();
        if (!rest) return prefix;
        if (/^[~+]/.test(rest)) return '';
        if (rest.startsWith('>') || rest.startsWith('.') || rest.startsWith(':') || rest.startsWith('[')) {
          return `${prefix}${rest.startsWith('>') ? ' ' + rest : rest}`;
        }
        return `${prefix} ${rest}`;
      }
      if (
        sel === prefix ||
        sel.startsWith(`${prefix} `) ||
        sel.startsWith(`${prefix}.`) ||
        sel.startsWith(`${prefix}>`) ||
        sel.startsWith(`${prefix}:`)
      ) {
        // Still block top-level sibling combinators directly off the container (`prefix ~ .host`).
        const afterPrefix = sel.slice(prefix.length).trim();
        if (/^[~+]/.test(afterPrefix)) return '';
        return sel;
      }
      return `${prefix} ${sel}`;
    })
    .filter(Boolean)
    .join(', ');
}

function readBalancedBlock(css: string, openBraceIdx: number): { body: string; nextIdx: number; balanced: boolean } {
  const len = css.length;
  let i = openBraceIdx + 1;
  let depth = 1;
  let quote: string | null = null;
  while (i < len && depth > 0) {
    const ch = css[i];
    if (quote) {
      if (ch === '\n' || ch === '\r' || ch === '\f') {
        // Unescaped newline ends string per CSS Syntax §4.3.5.
        quote = null;
        i++;
        continue;
      }
      if (ch === '\\' && i + 1 < len) {
        i += 2;
        continue;
      }
      if (ch === quote) quote = null;
      i++;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (ch === '{') {
      depth++;
    } else if (ch === '}') {
      depth--;
    }
    i++;
  }
  const balanced = depth === 0 && quote === null;
  const endIdx = depth === 0 ? i - 1 : len;
  return { body: css.slice(openBraceIdx + 1, Math.max(openBraceIdx + 1, endIdx)), nextIdx: i, balanced };
}

function parseAndScopeCssBlocks(css: string, scopePrefix: string): string {
  const out: string[] = [];
  let i = 0;
  const len = css.length;

  while (i < len) {
    while (i < len && /\s/.test(css[i])) i++;
    if (i >= len) break;

    if (css[i] === '@') {
      const start = i;
      let quote: string | null = null;
      while (i < len && (quote !== null || (css[i] !== '{' && css[i] !== ';'))) {
        const ch = css[i];
        if (quote) {
          if (ch === '\n' || ch === '\r' || ch === '\f') {
            quote = null;
          } else if (ch === '\\' && i + 1 < len) {
            i += 2;
            continue;
          } else if (ch === quote) {
            quote = null;
          }
        } else if (ch === '"' || ch === "'") {
          quote = ch;
        }
        i++;
      }
      if (i >= len) break;
      const header = css.slice(start, i).trim();
      if (css[i] === ';') {
        i++;
        continue;
      }
      const { body, nextIdx, balanced } = readBalancedBlock(css, i);
      i = nextIdx;
      if (!balanced || /[\r\n\f]/.test(header)) continue;
      const lowerHeader = decodeCssEscapesForCheck(header).toLowerCase();
      if (lowerHeader.startsWith('@media') || lowerHeader.startsWith('@supports')) {
        const inner = parseAndScopeCssBlocks(body, scopePrefix);
        if (inner) out.push(`${header} { ${inner} }`);
      } else if (lowerHeader.startsWith('@page')) {
        const safeDecls = sanitizeDocxCssDeclarations(body);
        if (safeDecls) out.push(`${header} { ${safeDecls} }`);
      }
      continue;
    }

    const selStart = i;
    let quote: string | null = null;
    while (i < len && (quote !== null || (css[i] !== '{' && css[i] !== '}'))) {
      const ch = css[i];
      if (quote) {
        if (ch === '\n' || ch === '\r' || ch === '\f') {
          quote = null;
        } else if (ch === '\\' && i + 1 < len) {
          i += 2;
          continue;
        } else if (ch === quote) {
          quote = null;
        }
      } else if (ch === '"' || ch === "'") {
        quote = ch;
      }
      i++;
    }
    if (i >= len || css[i] === '}') {
      i++;
      continue;
    }
    const rawSelectors = css.slice(selStart, i).trim();
    const { body: rawBody, nextIdx, balanced } = readBalancedBlock(css, i);
    i = nextIdx;
    if (!balanced || !rawSelectors) continue;
    if (DANGEROUS_CSS_VALUE_RE.test(decodeCssEscapesForCheck(rawSelectors))) continue;
    // Drop malformed rules containing nested braces to prevent CSS nesting scope escapes.
    if (/[{}]/.test(rawBody)) continue;
    const safeDecls = sanitizeDocxCssDeclarations(rawBody);
    if (!safeDecls) continue;
    const scopedSelectors = scopeSelectorList(rawSelectors, scopePrefix);
    if (scopedSelectors) {
      out.push(`${scopedSelectors} { ${safeDecls} }`);
    }
  }

  return out.join('\n');
}

/**
 * Strip comments/dangerous directives from a DOCX `<style>` block and scope every rule under `scopePrefix`.
 */
export function sanitizeDocxStyleText(cssText: string, scopePrefix = '.docx-container'): string {
  if (!cssText) return '';
  const withoutComments = stripCssComments(cssText).replace(/<\s*\/?\s*style\b/gi, '');
  return parseAndScopeCssBlocks(withoutComments, scopePrefix);
}

/**
 * Sanitize `<w:sym w:char="...">` attributes in DOCX XML strings so docx-preview@0.3.7's
 * `span.innerHTML = '&#x' + elem.char + ';'` can only receive strict hex code points.
 */
export function sanitizeDocxXmlSymbols(xmlText: string): string {
  if (!xmlText || !xmlText.includes('sym')) return xmlText;
  return xmlText.replace(
    /(<(?:\w+:)?sym\b[^>]*\b(?:\w+:)?char\s*=\s*)(["'])([^"']*)\2/gi,
    (_full, prefix: string, quote: string, rawVal: string) => {
      const cleaned = rawVal.trim().replace(/[^0-9a-fA-F]/g, '').slice(0, 6);
      const safeHex = cleaned || 'FFFD';
      return `${prefix}${quote}${safeHex}${quote}`;
    },
  );
}

/**
 * Pre-render DOCX archive hardening: neutralizes `<w:sym w:char="...">` HTML injection payloads
 * inside `word/*.xml` BEFORE `docx-preview` parses or touches `window.document`.
 */
export async function sanitizeDocxBlobBeforeRender(blob: Blob): Promise<Blob> {
  try {
    const JSZipMod = await import('jszip');
    const JSZip = JSZipMod.default || JSZipMod;
    const zip = await JSZip.loadAsync(blob);
    let modified = false;
    const xmlPaths = Object.keys(zip.files).filter(
      (name) => !zip.files[name].dir && /^word\/[^/]+\.xml$/i.test(name),
    );
    for (const path of xmlPaths) {
      const original = await zip.files[path].async('string');
      if (!original.includes('sym')) continue;
      const sanitized = sanitizeDocxXmlSymbols(original);
      if (sanitized !== original) {
        zip.file(path, sanitized);
        modified = true;
      }
    }
    if (!modified) return blob;
    return await zip.generateAsync({ type: 'blob', mimeType: blob.type || 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' });
  } catch {
    return blob;
  }
}

/**
 * Sanitize docx-preview's rendered DOM tree in place before attaching it to the host container.
 */
export function sanitizeDocxPreviewDom(root: HTMLElement, scopePrefix = '.docx-container'): void {
  root.querySelectorAll(DANGEROUS_DOCX_TAG_SELECTOR).forEach((el) => el.remove());

  root.querySelectorAll('style').forEach((styleEl) => {
    const safeCss = sanitizeDocxStyleText(styleEl.textContent || '', scopePrefix);
    if (!safeCss) {
      styleEl.remove();
    } else {
      styleEl.textContent = safeCss;
    }
  });

  root.querySelectorAll('*').forEach((el) => {
    const tagUpper = el.tagName.toUpperCase();
    if (tagUpper === 'STYLE') return;
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase();
      if (name.startsWith('on') || STRIPPED_ATTRS.has(name)) {
        el.removeAttribute(attr.name);
        continue;
      }
      if (name === 'style') {
        const safeInline = sanitizeDocxCssDeclarations(attr.value);
        if (safeInline) {
          el.setAttribute('style', safeInline);
        } else {
          el.removeAttribute(attr.name);
        }
        continue;
      }
      if (name === 'href' || name === 'xlink:href') {
        const val = attr.value.trim();
        if (tagUpper === 'A') {
          if (val && !/^(https?:|mailto:|#)/i.test(val)) {
            el.removeAttribute(attr.name);
          } else if (/^https?:/i.test(val)) {
            el.setAttribute('target', '_blank');
            el.setAttribute('rel', 'noopener noreferrer');
          }
        } else if (tagUpper === 'IMAGE') {
          // SVG <image> (used by VML v:imagedata) may only reference verified raster data: or blob: URIs.
          if (val && !isSafeDocxMediaDataUri(val) && !/^blob:/i.test(val)) {
            el.removeAttribute(attr.name);
          }
        } else {
          el.removeAttribute(attr.name);
        }
        continue;
      }
      if (name === 'src' || name === 'poster') {
        const val = attr.value.trim();
        if (val && !isSafeDocxMediaDataUri(val) && !/^blob:/i.test(val)) {
          el.removeAttribute(attr.name);
        }
      }
    }
  });
}
