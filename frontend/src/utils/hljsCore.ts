/**
 * Enterprise-curated highlight.js core bundle (Task 214 / A120).
 * Replaces full `highlight.js` (192 languages, ~1.06 MB minified) with the 26
 * languages actually encountered in enterprise engineering, ops, data & office docs.
 */
import hljs from 'highlight.js/lib/core'

import bash from 'highlight.js/lib/languages/bash'
import c from 'highlight.js/lib/languages/c'
import cpp from 'highlight.js/lib/languages/cpp'
import csharp from 'highlight.js/lib/languages/csharp'
import css from 'highlight.js/lib/languages/css'
import diff from 'highlight.js/lib/languages/diff'
import dockerfile from 'highlight.js/lib/languages/dockerfile'
import go from 'highlight.js/lib/languages/go'
import graphql from 'highlight.js/lib/languages/graphql'
import ini from 'highlight.js/lib/languages/ini'
import java from 'highlight.js/lib/languages/java'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import kotlin from 'highlight.js/lib/languages/kotlin'
import less from 'highlight.js/lib/languages/less'
import lua from 'highlight.js/lib/languages/lua'
import makefile from 'highlight.js/lib/languages/makefile'
import markdown from 'highlight.js/lib/languages/markdown'
import nginx from 'highlight.js/lib/languages/nginx'
import php from 'highlight.js/lib/languages/php'
import plaintext from 'highlight.js/lib/languages/plaintext'
import python from 'highlight.js/lib/languages/python'
import rust from 'highlight.js/lib/languages/rust'
import scss from 'highlight.js/lib/languages/scss'
import shell from 'highlight.js/lib/languages/shell'
import sql from 'highlight.js/lib/languages/sql'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import yaml from 'highlight.js/lib/languages/yaml'

const LANGUAGES: Array<[string, any, string[]?]> = [
  ['bash', bash, ['sh', 'zsh']],
  ['c', c, ['h']],
  ['cpp', cpp, ['c++', 'cc', 'cxx', 'hpp']],
  ['csharp', csharp, ['cs', 'c#']],
  ['css', css],
  ['diff', diff, ['patch']],
  ['dockerfile', dockerfile, ['docker']],
  ['go', go, ['golang']],
  ['graphql', graphql, ['gql']],
  ['ini', ini, ['toml', 'conf', 'properties']],
  ['java', java],
  ['javascript', javascript, ['js', 'jsx', 'mjs', 'cjs']],
  ['json', json, ['jsonc', 'jsonl']],
  ['kotlin', kotlin, ['kt']],
  ['less', less],
  ['lua', lua],
  ['makefile', makefile, ['make']],
  ['markdown', markdown, ['md']],
  ['nginx', nginx, ['nginxconf']],
  ['php', php],
  ['plaintext', plaintext, ['text', 'txt']],
  ['python', python, ['py']],
  ['rust', rust, ['rs']],
  ['scss', scss],
  ['shell', shell, ['console']],
  ['sql', sql, ['pgsql', 'postgres', 'postgresql', 'mysql', 'tsql']],
  ['typescript', typescript, ['ts', 'tsx']],
  ['xml', xml, ['html', 'htm', 'svg', 'vue', 'xhtml']],
  ['yaml', yaml, ['yml']],
]

for (const [name, grammar, aliases] of LANGUAGES) {
  hljs.registerLanguage(name, grammar)
  if (aliases && aliases.length > 0) {
    hljs.registerAliases(aliases, { languageName: name })
  }
}

export default hljs
