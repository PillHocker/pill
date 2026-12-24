# Pill for VS Code

Syntax highlighting for `.pill` files, written as a TextMate grammar.

## Install (local dev)

The extension is installed as a junction, so edits to this folder are picked up when you reload VS Code:

```powershell
New-Item -ItemType Junction `
  -Path "$env:USERPROFILE\.vscode\extensions\pill-lang.pill-0.1.0" `
  -Target "<repo>\editors\vscode-pill"
```

After that, run **Developer: Reload Window**. To package it instead: `npx @vscode/vsce package`, then `code --install-extension pill-0.1.0.vsix`.

## Scopes produced

| Pill construct | Scope |
|---|---|
| `fn foo(` | `entity.name.function.declaration.pill` |
| `foo(...)` | `entity.name.function.call.pill` |
| `x.method(...)` | `entity.name.function.member.pill` |
| parameters `a: T` | `variable.parameter.pill` |
| `let x` | `variable.other.declaration.let.pill` |
| `var x` | `variable.other.declaration.var.pill` |
| `for x in` | `variable.other.declaration.loop.pill` |
| `x.field`, `Foo { field: … }` | `variable.other.property.pill` |
| struct field decl | `variable.other.property.declaration.pill` |
| `struct Foo` / `enum Foo` | `entity.name.type.struct.pill` / `entity.name.type.enum.pill` |
| enum variants | `variable.other.enummember.pill` |
| PascalCase identifiers | `entity.name.type.pill` |
| `SCREAMING_CASE` | `variable.other.constant.pill` |
| `i32`, `u8`, `usize`, … | `support.type.primitive.pill` |
| `@size_of`, `mem_alloc`, … | `support.function.builtin.pill` |
| `import a.b` | `entity.name.namespace.pill` |
| `b'x'`, `"..."`, `\n` | `string.*`, `constant.character.escape.pill` |
| control / storage keywords | `keyword.control.*`, `storage.type.*`, `storage.modifier.*` |

To see what scope a token has, run **Developer: Inspect Editor Tokens and Scopes**.

## Custom colors

Your color theme picks the colors. To set your own colors for Pill, add rules to `settings.json`:

```jsonc
"editor.tokenColorCustomizations": {
  "textMateRules": [
    { "scope": "variable.parameter.pill",               "settings": { "foreground": "#E5C07B", "fontStyle": "italic" } },
    { "scope": "variable.other.declaration.let.pill",   "settings": { "foreground": "#61AFEF" } },
    { "scope": "variable.other.declaration.var.pill",   "settings": { "foreground": "#E06C75", "fontStyle": "underline" } },
    { "scope": "variable.other.property",               "settings": { "foreground": "#56B6C2" } },
    { "scope": "variable.other.constant.pill",          "settings": { "foreground": "#D19A66", "fontStyle": "bold" } },
    { "scope": "entity.name.function.declaration.pill", "settings": { "foreground": "#C678DD", "fontStyle": "bold" } },
    { "scope": "support.function.builtin.pill",         "settings": { "foreground": "#98C379" } }
  ]
}
```

## Limits

A TextMate grammar works on regular expressions. It can't tell a local variable from a global, find a variable's uses after its declaration, or report errors. To get that, add a language server that provides **semantic tokens** and **diagnostics**. The compiler's lexer, parser, and `sema` passes already have the data it would need.
