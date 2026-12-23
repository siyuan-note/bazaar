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
   - Lines are sorted by `owner/repo`, so each author's packages stay together. Put the new line near that position; a misplaced line won't fail the check — the `Reorder Lists` workflow re-sorts the file after merge.
   - Each PR may only be one of: add exactly 1 new package; change maintainer (add 1 new `owner/repo` and delete the old `owner/repo` with the same type and same GitHub repository name); or delist one or more packages only. Do not mix adding/changing with unrelated delistings in the same PR.

3. **Open a PR**

   Commit your changes and open a Pull Request to the `main` branch of this repo. Follow the repository's Pull Request template in the PR body.

4. **Wait for review and merge**

   The PR Check workflow runs automatically to verify that the new package meets bazaar rules (e.g. release, required files, metadata fields). Maintainers will also review. Please make changes as requested.

   If your account already has packages listed in the bazaar and the PR only adds one of your own packages or delists your own packages, it will be merged automatically with no manual review. Maintainer changes, first-time listings, and anything outside your own entries still require review.

   Automatic merges are retried about every 30 minutes, so the merge can lag a few minutes behind the check. If the bazaar index is still being rebuilt, it waits for the index to catch up first (normally minutes; if some package keeps failing to index, up to about 6 hours). A PR may also be sent to maintainers instead — for example when the package name is already taken, or when delisting a package marked as deprecated — and you will get a comment explaining why. Either way there is no need to reopen the PR.

   If the PR Check workflow fails, update your changes using the check output. Do not open a new pull request. After you fix the package repo (e.g. update the Latest Release / `package.zip`), a scheduled job runs about every 20 minutes and re-checks open PRs that are not yet `ci-passed` by activity (Release changes are prioritized; idle PRs are checked less often) and updates the check comment. Maintainers can also add the `Check` label or run the workflow manually for an immediate re-check.

5. **Successfully listed**

   After the review passes and the PR is merged, the bazaar index will update within minutes and the package will appear in the SiYuan bazaar (you may need to restart SiYuan once to refresh the bazaar index cache).

## Updating a bazaar package

No need to open another PR. Release a new version in your package repository. The bazaar index will pull updates automatically.

Under normal circumstances, the community bazaar repo updates the index and deploys every hour. You can check the deployment status on the [Stage workflow page](https://github.com/siyuan-note/bazaar/actions/workflows/stage.yml).

If it has not been updated for a long time, there may be an issue with the update (for example, the metadata version was not bumped). First check whether your repository has an open [Stage check failure issue](https://github.com/siyuan-note/bazaar/issues?q=is%3Aissue+is%3Aopen+label%3Astage-fail) (label `stage-fail`); you can also inspect the latest Stage workflow logs.

## Deprecating a bazaar package

Deprecation is a recommendation state for a package that remains available but is no longer a good default choice, for example because it is no longer maintained or has a maintained successor. It is different from delisting or a security block: a deprecated package stays in its type TXT list and continues to be indexed, released, installed, updated and enabled.

The bazaar maintainers own the central [`deprecated.json`](./deprecated.json) registry and make the final decision on every deprecation. Package authors and community members may propose a change through a dedicated PR, but a package must not declare its own deprecation metadata in `plugin.json`, `theme.json` or another package manifest.

A deprecation PR must modify only `deprecated.json`. The root object contains `plugins`, `themes`, `icons`, `templates` and `widgets`; each object is keyed by the exact listed `owner/repo`. The presence of a key marks that package as deprecated. An empty object uses the generic client message; an optional localized `reason` must include `default`; optional `alternatives` are ordered `owner/repo` values that must each belong to exactly one type list. Alternatives may cross package types, for example a widget pointing at a plugin.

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

Both the deprecated source and every alternative must remain listed in the corresponding type TXT file, and each alternative must be listed in exactly one type. Alternatives may themselves be deprecated, although maintainers should verify that the recommendation is still useful. Stage then writes two generated fields: `alternatives`, which keeps only same-type targets as package names for clients that open an alternative using the source package type, and `choices`, which carries every target as `{"packageType", "name"}` and is what clients need to jump across package types. To restore a package to the normal state, remove its key from `deprecated.json`; the next Stage run clears the generated deprecation fields. Do not edit `stage/*.json` manually.

## Changing maintainers

If the original author can no longer maintain a listed bazaar package, a new maintainer may take it over. Changing maintainers requires a dedicated PR (one package per PR) and will only be merged after the original maintainer confirms.

### Submission process

1. **Prepare the new repository**

   The new maintainer should have a GitHub repository that can publish Releases (common approaches: fork the original repository, or have the original author transfer the repository). The repository must contain a valid bazaar package and publish a Latest Release that includes `package.zip`.

2. **Edit the bazaar package list TXT file**

   In the list file for the corresponding type: remove the old `owner/repo` line and add the new `owner/repo` line.

   - Example: change `alice/foo-plugin` to `bob/foo-plugin`.
   - The `name` in the package metadata should stay the same as the previously listed package so users still recognize it as the same bazaar package; the `url` must be updated to the new repository address.
   - A maintainer change counts as a package update: the manifest `version` must be higher than the previously listed version, and you must publish a Latest Release with a new `package.zip`.

3. **Open a PR and ask the original maintainer to confirm**

   After opening a Pull Request to the `main` branch of this repository, `@` the original maintainer in the PR, explain why you are taking over and your maintenance plan, and ask them to confirm they agree to the change.

   If the original maintainer does not agree, the PR will not be merged.

4. **Wait for review and merge**

   PR Check will verify the new repository against the listing rules. After the original maintainer confirms and checks pass, maintainers will merge the PR. Once merged, the bazaar index will update to the new `owner/repo`.

### About download counts and other statistics

Bazaar package statistics are currently keyed by `owner/repo`. After a maintainer change, statistics from the old repository (such as download counts) are **not inherited by default**.

To migrate statistics, all of the following are required:

1. The new maintainer requests the migration in the PR, or by opening a new [issue](https://github.com/siyuan-note/bazaar/issues) in this repository;
2. The original author replies and agrees;
3. After confirmation, a SiYuan maintainer migrates the data manually on the server side.

## Why is the repo named bazaar?

The name is inspired by the book _[The Cathedral and the Bazaar](https://en.wikipedia.org/wiki/The_Cathedral_and_the_Bazaar)_. The goal is not to be unconventional, but to continue the tradition of open source software.

## Other questions

If you need help from a bazaar maintainer, describe the situation and mention the relevant maintainer directly in the same message. Reply in the relevant issue or PR if one exists; otherwise, open a new [issue](https://github.com/siyuan-note/bazaar/issues).
