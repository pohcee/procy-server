# Procy documentation

The source of the documentation at [procy.sh/docs](https://procy.sh/docs/). It covers both
[hosted Procy](https://procy.sh/docs/hosted/) and [self-hosted servers](https://procy.sh/docs/self-hosting/).

The pages are Markdown files in [content](content), built with [Hugo](https://gohugo.io). The
[Build docs workflow](../.github/workflows/build-docs.yml) checks and builds every pull request, and publishes `main`;
it also has the Hugo version to use.

Check and preview your changes from this folder:

```shell
npx markdownlint-cli content/
hugo server
```

## Translations

The docs come in German, French, Spanish, Brazilian Portuguese, Japanese and Italian too, one folder per language
(`content.de`, …) with the same file names as `content`. The API reference is in English only.

You can change an English page alone. Its translations then show a note that leads to the English page until they are
brought up to date. When you translate a page:

- Keep the headings (number, order and levels), code blocks, shortcodes and link targets of the English page. Links stay
  `/docs/...` in every language: the site leads them to the reader's language.
- Leave `aliases` out of the front matter.
- Run `scripts/translations.py finish <language> <page>`. It adds the English heading ids, so links to a section work in
  every language, records the English page the translation was made from, and checks the structure.
  `scripts/translations.py check` lists missing and outdated pages.

The interface texts are in `i18n`, the texts of the diagrams in `image-texts`; run `scripts/diagrams.py` after changing
those or a diagram.

## API reference

The API reference at [procy.sh/docs/api](https://procy.sh/docs/api/) is built from [api-doc](../api-doc).
