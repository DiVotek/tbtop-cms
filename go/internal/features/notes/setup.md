## Name, logo and favicon

The favicon is a picture the editor uploads. The cms does not generate one, nor its other sizes.

## Translating texts

Word both in the host's `lang/{locale}.json`: its own texts by their English text, the cms's under
`tbtop-cms::`. `cmslang.Check(lang.Files)` in a test catches a typo in a key.
