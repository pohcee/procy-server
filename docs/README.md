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

The API reference at [procy.sh/docs/api](https://procy.sh/docs/api/) is built from [api-doc](../api-doc).
