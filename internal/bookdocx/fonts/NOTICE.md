# Bundled Noto font notices

The nine font files are unchanged copies of the official Noto monthly release
`noto-monthly-release-2026.03.01`, commit
`67b512485069e86f2e06413c46b8394d3358021d`. Every file was compared byte-for-byte
with its pinned upstream URL on 6 December 2026. Their embedded name tables
identify the SIL Open Font License 1.1. `LICENSE` contains that full licence and
the applicable copyright notices.

The font-specific terms are distinct from the Apache licence on the monthly
build repository tooling. The prior Apache-only notice here did not describe
these font binaries. No font, family name or glyph was modified.

| Family | Exact upstream family release | Original licence |
| --- | --- | --- |
| Noto Sans | [NotoSans-v2.015](https://github.com/notofonts/latin-greek-cyrillic/tree/c4a321e123e4d4ff315f57f4e0adf294fe3a95be) | [OFL.txt](https://raw.githubusercontent.com/notofonts/latin-greek-cyrillic/c4a321e123e4d4ff315f57f4e0adf294fe3a95be/OFL.txt) |
| Noto Sans Bengali | [NotoSansBengali-v3.011](https://github.com/notofonts/bengali/tree/85d80394cbbbb798ca0a41c983902e6cf77be3a3) | [OFL.txt](https://raw.githubusercontent.com/notofonts/bengali/85d80394cbbbb798ca0a41c983902e6cf77be3a3/OFL.txt) |
| Noto Sans Devanagari | [NotoSansDevanagari-v2.006](https://github.com/notofonts/devanagari/tree/bb8d2566a1708ef2dcc6396ee2eb261a18967f76) | [OFL.txt](https://raw.githubusercontent.com/notofonts/devanagari/bb8d2566a1708ef2dcc6396ee2eb261a18967f76/OFL.txt) |
| Noto Sans Symbols2 | [NotoSansSymbols2-v2.008](https://github.com/notofonts/symbols/tree/25b00f0d3f40873a005287514ba2a48558655314) | [OFL.txt](https://raw.githubusercontent.com/notofonts/symbols/25b00f0d3f40873a005287514ba2a48558655314/OFL.txt) |

The Bengali release licence retains its 2022 copyright line; the font binaries
also carry a 2025 copyright line. Both are preserved in `LICENSE`.

| File | SHA-256 | Pinned upstream bytes |
| --- | --- | --- |
| NotoSans-Regular.ttf | `478c558ea716033cd60c03438f628dfa75694dcf6b5f6d505a2f05fd2b4f3823` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSans/hinted/ttf/NotoSans-Regular.ttf) |
| NotoSans-Bold.ttf | `1df075a380fc7cb898acf64c1f7b3b4dd780de3caa860178bf929de35817a913` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSans/hinted/ttf/NotoSans-Bold.ttf) |
| NotoSans-Italic.ttf | `467e3f89eeca4108bb8710a2b9e0cf2281ac56d5b0609211a83776d0505eecb5` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSans/hinted/ttf/NotoSans-Italic.ttf) |
| NotoSans-BoldItalic.ttf | `1b602a9d6353be42c91df097a4857b69fa2696f26703d7a33b54a15d87c2622c` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSans/hinted/ttf/NotoSans-BoldItalic.ttf) |
| NotoSansBengali-Regular.ttf | `b55c62ee531e3214da6c0701daecea89a52ba42db7d8206b92e6b51f397a3193` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSansBengali/hinted/ttf/NotoSansBengali-Regular.ttf) |
| NotoSansBengali-Bold.ttf | `923c6a4c2eb618a57ed83f4bca855b4f5287b87906a4d9df40a2ffa8ebd8c2e8` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSansBengali/hinted/ttf/NotoSansBengali-Bold.ttf) |
| NotoSansDevanagari-Regular.ttf | `306b53ecfb182a504dd8a7446093c316387d2fd8dc350d0792ed1753fe0996cd` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSansDevanagari/hinted/ttf/NotoSansDevanagari-Regular.ttf) |
| NotoSansDevanagari-Bold.ttf | `3ad8362a06271814869838dcc3d161b13c9fb97681b627af1f7f283ea9387d56` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSansDevanagari/hinted/ttf/NotoSansDevanagari-Bold.ttf) |
| NotoSansSymbols2-Regular.ttf | `c4a0a80f0041ce4be81e2478faad22776d23edb98ae3f0d19bd37044820ecf9d` | [source](https://raw.githubusercontent.com/notofonts/notofonts.github.io/67b512485069e86f2e06413c46b8394d3358021d/fonts/NotoSansSymbols2/hinted/ttf/NotoSansSymbols2-Regular.ttf) |

Keep `LICENSE` and this notice with redistributed font copies. The production
image copies this directory to `/usr/share/fonts/bookdocx/`. Distributions of
standalone binaries that embed these fonts must also supply the notices. The
OFL applies to the fonts, not to documents merely created using them.
