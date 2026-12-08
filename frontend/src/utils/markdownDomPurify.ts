export const domPurifyForbidTags = ['script', 'style', 'object', 'embed', 'form', 'input'] as const;
export const domPurifyForbidAttr = ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'onblur'] as const;

export const domPurifyAllowedUriRegexp =
  /^(?:(?:(?:f|ht)tps?|mailto|tel|callto|cid|xmpp|blob):|data:image\/(?:png|jpe?g|gif|webp|avif|bmp|x-icon|vnd\.microsoft\.icon);|(?:resource|storage|local|minio|cos|tos|s3|oss|ks3|obs):|[^a-z]|[a-z+.\-]+(?:[^a-z+.\-:]|$))/i;

/** Shared DOMPurify security options (FORBID_*, URI scheme, DOM flags). */
export const domPurifySecurityOptions = {
  ALLOWED_URI_REGEXP: domPurifyAllowedUriRegexp,
  FORBID_TAGS: [...domPurifyForbidTags],
  FORBID_ATTR: [...domPurifyForbidAttr],
  KEEP_CONTENT: true,
  RETURN_DOM: false,
  RETURN_DOM_FRAGMENT: false,
  RETURN_DOM_IMPORT: false,
  SANITIZE_DOM: true,
  SANITIZE_NAMED_PROPS: true,
  WHOLE_DOCUMENT: false,
} as const;

/** Shared DOMPurify hooks: strip scripts/event attrs; noopener links; alt on images. */
export const domPurifySecurityHooks = {
  beforeSanitizeElements: (currentNode: Node) => {
    if (!('tagName' in currentNode) || !('hasAttribute' in currentNode)) return;
    const element = currentNode as Element;
    if (element.tagName === 'SCRIPT') {
      element.remove();
      return;
    }
    domPurifyForbidAttr.forEach((attr) => {
      if (element.hasAttribute(attr)) {
        element.removeAttribute(attr);
      }
    });
    // target is allowed only so the afterSanitizeElements hook can add
    // target="_blank" together with rel="noopener noreferrer"; never keep an
    // author-supplied value (SVG <a>, <area>, non-http hrefs skip the hook).
    if (element.hasAttribute('target')) {
      element.removeAttribute('target');
    }
  },
  afterSanitizeElements: (currentNode: Node) => {
    if (!('tagName' in currentNode) || !('getAttribute' in currentNode)) return;
    const element = currentNode as Element;
    if (element.tagName === 'A') {
      const href = element.getAttribute('href');
      if (href && href.startsWith('http')) {
        element.setAttribute('rel', 'noopener noreferrer');
        element.setAttribute('target', '_blank');
      }
    }
    if (element.tagName === 'IMG' && !element.getAttribute('alt')) {
      element.setAttribute('alt', '');
    }
  },
};

/** Chat markdown links must never replace the conversation page. */
export const markdownDomPurifySecurityHooks = {
  ...domPurifySecurityHooks,
  afterSanitizeElements: (currentNode: Node) => {
    domPurifySecurityHooks.afterSanitizeElements(currentNode);
    if (!('tagName' in currentNode) || !('getAttribute' in currentNode)) return;
    const element = currentNode as Element;
    if (element.tagName === 'A' && element.getAttribute('href')) {
      const className = element.getAttribute('class') || '';
      if (/\bprotected-resource-card\b/.test(className) || element.hasAttribute('download')) {
        element.removeAttribute('target');
        return;
      }
      element.setAttribute('rel', 'noopener noreferrer');
      element.setAttribute('target', '_blank');
    }
  },
};

/** Shared DOMPurify config for chat / dev markdown (KaTeX + Mermaid SVG).
 *  NOTE (FE-5): Never combine USE_PROFILES with ALLOWED_TAGS / ALLOWED_ATTR —
 *  DOMPurify silently discards explicit allowlists whenever USE_PROFILES is set.
 */
export const markdownDomPurifyConfig = {
  ALLOWED_TAGS: [
    'p', 'br', 'hr', 'strong', 'b', 'em', 'i', 'u', 's', 'del', 'ins', 'sub', 'sup',
    'mark', 'kbd', 'small', 'abbr', 'code', 'pre', 'ul', 'ol', 'li', 'dl', 'dt', 'dd',
    'blockquote', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'a', 'span',
    'table', 'caption', 'colgroup', 'col', 'thead', 'tbody', 'tfoot', 'tr', 'th', 'td',
    'img', 'figure', 'figcaption', 'div', 'details', 'summary', 'think', 'button',
    'svg', 'g', 'path', 'rect', 'circle', 'ellipse', 'line', 'polygon',
    'polyline', 'text', 'tspan', 'defs', 'marker', 'filter',
    'clippath', 'lineargradient', 'radialgradient', 'stop', 'pattern',
    'image', 'desc', 'title', 'switch', 'symbol', 'mask',
    'math', 'annotation', 'semantics', 'mo', 'mi', 'mn', 'ms', 'mtext', 'mspace',
    'mrow', 'mfrac', 'msqrt', 'mroot', 'mstyle', 'merror', 'mpadded', 'mphantom',
    'mfenced', 'menclose', 'msub', 'msup', 'msubsup', 'munder', 'mover', 'munderover',
    'mmultiscripts', 'mprescripts', 'none', 'mtable', 'mtr', 'mtd',
  ],
  ALLOWED_ATTR: [
    'href', 'title', 'target', 'rel', 'open', 'colspan', 'rowspan', 'align', 'valign',
    'scope', 'start', 'reversed', 'loading', 'decoding',
    'data-tooltip', 'data-url', 'data-kb-id', 'data-chunk-id', 'data-doc', 'data-slug',
    'data-entity-kind', 'data-entity-id', 'class', 'role', 'tabindex', 'src', 'alt',
    'data-protected-src', 'data-img-loading', 'data-artifact-index', 'data-protected-resource',
    'download', 'width', 'height', 'style', 'id', 'type', 'aria-label', 'aria-expanded',
    'aria-controls', 'data-mermaid', 'disabled',
    'd', 'fill', 'stroke', 'stroke-width', 'stroke-linecap', 'stroke-linejoin',
    'stroke-dasharray', 'stroke-dashoffset', 'stroke-miterlimit', 'stroke-opacity',
    'fill-opacity', 'opacity', 'transform', 'viewbox', 'preserveaspectratio',
    'x', 'y', 'x1', 'y1', 'x2', 'y2', 'cx', 'cy', 'rx', 'ry', 'r',
    'dx', 'dy', 'text-anchor', 'dominant-baseline', 'font-family', 'font-size',
    'font-weight', 'font-style', 'letter-spacing', 'word-spacing',
    'marker-start', 'marker-mid', 'marker-end', 'markerunits', 'markerwidth',
    'markerheight', 'refx', 'refy', 'orient', 'points', 'offset',
    'gradientunits', 'gradienttransform', 'spreadmethod', 'stop-color', 'stop-opacity',
    'patternunits', 'patterntransform', 'clippathunits', 'maskunits',
    'filterunits', 'primitiveunits', 'xmlns', 'xmlns:xlink', 'xlink:href',
    'version', 'baseprofile', 'enable-background', 'overflow', 'visibility',
    'display', 'pointer-events', 'cursor', 'data-emit', 'direction',
    'mathvariant', 'encoding', 'aria-hidden', 'stretchy', 'lspace', 'rspace',
    'fence', 'separator', 'accent', 'accentunder', 'movablelimits', 'symmetric',
    'maxsize', 'minsize', 'mathsize', 'mathcolor', 'mathbackground', 'scriptlevel',
    'displaystyle', 'columnalign', 'rowalign', 'columnspacing', 'rowspacing',
    'columnlines', 'rowlines', 'frame', 'linethickness', 'numalign', 'denomalign',
    'bevelled', 'voffset', 'notation',
  ],
  ADD_TAGS: ['think'],
  ADD_ATTR: ['target'],
  ...domPurifySecurityOptions,
};
