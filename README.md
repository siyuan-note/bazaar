# SiYuan community bazaar <a title="Hits" target="_blank" href="https://github.com/siyuan-note/bazaar"><img src="https://hits.b3log.org/siyuan-note/bazaar.svg"></a>

**English** | [简体中文](./README.zh-CN.md)

## Bazaar package development samples

- [SiYuan plugin sample](https://github.com/siyuan-note/plugin-sample), maintained by the SiYuan team; please refer to the README in the repository for plugin-related specifications.
- [SiYuan plugin sample (Vite & Svelte)](https://github.com/siyuan-note/plugin-sample-vite-svelte), maintained by the community
- [SiYuan plugin sample (Vite & Vue3)](https://github.com/siyuan-note/plugin-sample-vite-vue), maintained by the community
- [SiYuan theme sample](https://github.com/siyuan-note/theme-sample)
- [SiYuan icon sample](https://github.com/siyuan-note/icon-sample)
- [SiYuan template sample](https://github.com/siyuan-note/template-sample)
- [SiYuan widget sample](https://github.com/siyuan-note/widget-sample)

## Submitting a bazaar package

If you have developed a plugin, theme, icon, template or widget and want to list it in the SiYuan community bazaar, follow these steps:

**Authorization requirement**: The submitter must be the package author, or have the author's authorization, to list the package in the SiYuan community bazaar, display its metadata and documentation, and cache and distribute `package.zip`; the license used by the package must permit redistribution.

1. **Fork this repository**

   Fork [siyuan-note/bazaar](https://github.com/siyuan-note/bazaar) on GitHub. If you have already forked, sync with the latest main branch first.

2. **Edit the bazaar package list TXT file**

   In the repo root there are five list files: `plugins.txt`, `themes.txt`, `icons.txt`, `templates.txt`, `widgets.txt`.
   Add one line to the file that matches your package type. Format: `owner/repo` (owner is your GitHub username or org name, repo is the bazaar package repository name).

   - One `owner/repo` per line, with no extra commas, empty lines, or repeated entries.
   - Example: `siyuan-note/plugin-sample`.
   - Insert the new line in alphabetical order by `owner/repo`, keeping each author's packages together. The exact position does not affect the check.
   - Each PR may add one package, change the maintainer of one package, or delist one or more packages. For a maintainer change, replace the `owner/repo` entry in the same list and keep the GitHub repository name unchanged.

3. **Open a PR**

   Commit your changes and open a Pull Request to the `main` branch of this repo. Follow the repository's Pull Request template in the PR body.

4. **Wait for review and merge**

   PR Check verifies that the latest release, required files, and package manifest meet the bazaar guidelines.

   If you already have a package listed, PRs to add or delist your own packages usually merge automatically. First-time listings, maintainer changes, and submissions on behalf of others require manual review.

   Automatic merging may take some time after checks pass. Please watch the PR for updates.

   If a check fails, follow the latest feedback on the PR. Push fixes to the same PR to run the checks again. If you only updated the release or `package.zip` in your package repository, wait for the next scheduled check.

5. **Successfully listed**

   New packages usually appear in the bazaar within a few minutes of the merge. If you still don't see your package, restart SiYuan to refresh the list.

## Updating a bazaar package

Increment `version` in the package manifest, then publish a new release with the updated `package.zip` in your package repository. You don't need to open another PR.

The bazaar checks for new releases periodically. You can track updates on the [Stage workflow page](https://github.com/siyuan-note/bazaar/actions/workflows/stage.yml).

If the new version hasn't appeared, look for your repository in the [open Stage failure issues](https://github.com/siyuan-note/bazaar/issues?q=is%3Aissue+is%3Aopen+label%3Astage-fail) or check the latest Stage logs.

## Deprecating a bazaar package

Consider deprecating a package if it is no longer maintained or has a maintained replacement. The bazaar stops recommending deprecated packages to new users, but users can still install, enable, and update them.

The bazaar maintainers own the central [`deprecated.json`](./deprecated.json) registry and make the final decision on every deprecation. Package authors and community members may propose a change through a dedicated PR, but a package must not declare its own deprecation metadata in `plugin.json`, `theme.json` or another package manifest.

Change only `deprecated.json` in the PR. Under the appropriate package type, add an entry using the exact `owner/repo` from the list. For example:

```json
{
  "plugins": {
    "owner/old-plugin": {
      "reason": {
        "default": "This package is no longer maintained",
        "zh-CN": "该包已停止维护"
      },
      "alternatives": ["owner/new-plugin"]
    }
  },
  "themes": {},
  "icons": {},
  "templates": {},
  "widgets": {}
}
```

- Use `{}` for the standard message. To explain the deprecation, provide a `reason` with a `default` message and any translations.
- Optionally list replacements by `owner/repo` in `alternatives`, in order of preference. You can recommend a different package type, such as a plugin to replace a widget.
- Keep the original package and its replacements listed. Each replacement must appear in exactly one type list. If a replacement is also deprecated, make sure it is still worth recommending.

To undo deprecation, remove the entry from `deprecated.json`. The bazaar updates automatically. You don't need to edit `stage/*.json`.

## Changing maintainers

If the original author can no longer maintain a listed bazaar package, a new maintainer may take it over. Changing maintainers requires a dedicated PR (one package per PR) and will only be merged after the original maintainer confirms.

### Submission process

1. **Prepare the new repository**

   The new maintainer should have a GitHub repository that can publish Releases (common approaches: fork the original repository, or have the original author transfer the repository). The repository must contain a valid bazaar package and publish a Latest Release that includes `package.zip`.

2. **Edit the bazaar package list TXT file**

   Replace the original `owner/repo` entry with the new one in the same list.

   - Example: change `alice/foo-plugin` to `bob/foo-plugin`.
   - The `name` in the package metadata should stay the same as the previously listed package so users still recognize it as the same bazaar package; the `url` must be updated to the new repository address.
   - A maintainer change counts as a package update: the manifest `version` must be higher than the previously listed version, and you must publish a Latest Release with a new `package.zip`.

3. **Open a PR and ask the original maintainer to confirm**

   Open a PR against this repository's `main` branch. Mention the original maintainer, explain why you are taking over and how you plan to maintain the package, and ask them to confirm in a reply.

4. **Wait for review and merge**

   PR Check will verify the new repository against the listing rules. After the original maintainer confirms and checks pass, maintainers will merge the PR. Once merged, the bazaar index will update to the new `owner/repo`.

### About download counts and other statistics

Bazaar package statistics are currently keyed by `owner/repo`. After a maintainer change, statistics from the old repository (such as download counts) are **not inherited by default**.

To transfer these statistics:

1. The new maintainer requests the transfer in the PR or opens an [issue](https://github.com/siyuan-note/bazaar/issues).
2. The original author replies to confirm their consent.
3. A SiYuan maintainer verifies the request and transfers the statistics.

## Why is the repo named bazaar?

The name is inspired by the book _[The Cathedral and the Bazaar](https://en.wikipedia.org/wiki/The_Cathedral_and_the_Bazaar)_. The goal is not to be unconventional, but to continue the tradition of open source software.

## Other questions

If you need help from a bazaar maintainer, describe the situation and mention the relevant maintainer directly in the same message. Reply in the relevant issue or PR if one exists; otherwise, open a new [issue](https://github.com/siyuan-note/bazaar/issues).
