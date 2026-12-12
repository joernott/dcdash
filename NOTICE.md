# Third-party notices

dcdash is licensed under the [GNU General Public License v3.0 or later](LICENSE). Its binary
embeds the web interface, which bundles works of others. Their licenses are listed in
`web/package.json` and `go.mod` with their dependencies; the works below need attribution
or are notable for other reasons.

## Font Awesome Free

The icons on the buttons are from [Font Awesome Free](https://fontawesome.com) 7 by
Fonticons, Inc.: arrow-rotate-left, arrows-rotate, bolt-lightning, bookmark, display,
key, lock-open, magnifying-glass, pencil, plus, power-off, users (solid), moon and trash-can
(regular).

- Icons: [Creative Commons Attribution 4.0 International](https://creativecommons.org/licenses/by/4.0/)
  (CC BY 4.0). dcdash uses the path data of the icons unchanged, drawn in the current text
  color.
- Code (the npm packages `@fortawesome/free-solid-svg-icons` and
  `@fortawesome/free-regular-svg-icons`): MIT.

See <https://fontawesome.com/license/free>. The Ctrl+Alt+Del icon of the console is dcdash's
own, after the one in Proxmox VE.

## noVNC

The VNC console uses [noVNC](https://github.com/novnc/noVNC) (`@novnc/novnc`), licensed under
the [Mozilla Public License 2.0](https://www.mozilla.org/en-US/MPL/2.0/). Its source is
available from the link above.

## xterm.js

The terminal uses [xterm.js](https://github.com/xtermjs/xterm.js) (`@xterm/xterm`,
`@xterm/addon-fit`), licensed under the MIT license.

## d3-hierarchy

The dependency tree of the switches is laid out with
[d3-hierarchy](https://github.com/d3/d3-hierarchy) (`d3-hierarchy`), licensed under the ISC
license.

## CodeMirror and yaml

The workflow and form editors use [CodeMirror 6](https://codemirror.net/) (`codemirror`,
`@codemirror/*`, `@lezer/highlight`), licensed under the MIT license, and the YAML library
[yaml](https://github.com/eemeli/yaml), licensed under the ISC license.

## Vueform

The forms of workflows are rendered with [Vueform](https://github.com/vueform/vueform)
(`@vueform/vueform`, with its theme "vueform" and its English and German messages), licensed
under the MIT license. dcdash maps the theme's colors to its own.
