---
name: release
description: Use when the user asks to cut, start, tag, publish, approve, or check a clawker release or release candidate, or asks how to release clawker. Covers the release bot workflow, the approval step, and the checks before and after.
---

# release

A release starts with the `Release` workflow
([release.yml](../../../.github/workflows/release.yml)). No person and no agent
pushes a release tag. The mechanism and its reasons are in the Serena
`tech_stack` memory, `Release` entry.

The user operates releases from a phone. Give browser links and the names of
the buttons. Give shell commands only when the user asks for them.

## Limits for the agent

- Start a release run only when the user asks for that release in this
  conversation.
- Do not approve the `release` environment. Only its required reviewers can,
  and the approval is the access control.
- Do not create, move, or delete a tag or a GitHub release by other means.
- Do not change the `release` environment, the `releases` tag ruleset, the
  release App, or their secrets and variables.

## Which request

- New release: do the full procedure.
- Check a release: do only step 6 for that tag. Start no run.
- Approve a release: find the `Release` run that waits
  (`gh run list --workflow release.yml --status waiting --json url,displayTitle`),
  then give the user its link and the approval steps from step 4. Start no
  run.

## Procedure

1. Get the tag name.
   - Form: `vYYYY.M.N` (year, month, counter in that month), for example
     `v2026.12.1`. Release candidate: `v2026.12.1-rc.1`.
   - If the user gave no tag, read the newest tags
     (`git ls-remote --tags origin`), propose the next one, and wait for the
     user to agree.
2. Do the checks. Stop and report if one fails.
   - The tag does not exist.
   - The newest commit on `main` is the commit to release, and its CI run and
     CodeQL run are green. Record its SHA.
   - `CHANGELOG.md` has a section for the version when the release changes the
     user surface. The changelog is curated; ask the user if you are not sure.
     A release candidate does not need a section.
3. Start the run: `make release VERSION=<tag>`. Then get the run:
   `gh run list --workflow release.yml --event workflow_dispatch --limit 1 --json url,displayTitle,headSha`.
   The title must be `Release <tag>`; the `url` is the link for the user.
   `headSha` must be the SHA from step 2. If it is not, `main` moved before
   the run started: tell the user to not approve and to cancel the run, then
   start again from step 2.
   If the start command is refused,
   give the user the browser steps:
   <https://github.com/schmitthub/clawker/actions/workflows/release.yml>,
   "Run workflow", branch `main`, tag name, "Run workflow".
4. Give the user the link to the run and the approval steps: open the run,
   "Review deployments", select `release`, "Approve and deploy". The run waits
   until a required reviewer approves. Do not poll for the approval in a loop
   without end; the user tells you when it is done.
5. After approval, the chain is:
   - `Release`: creates the tag on `main` as the release App.
   - `Release Publish` ([release-publish.yml](../../../.github/workflows/release-publish.yml)):
     starts from the tag push, validates the tag, and calls
     [release-build.yml](../../../.github/workflows/release-build.yml)
     (goreleaser, cosign signatures, attestations, GitHub release).
6. Verify, then report with links.
   - `Release` run: success.
   - `Release Publish` run for the tag: `Validate` and `Build / Build` success.
   - Release page `https://github.com/schmitthub/clawker/releases/tag/<tag>`:
     not a draft; archives for darwin and linux, amd64 and arm64; SBOM files;
     `checksums.txt` and `checksums.txt.sigstore.json`.
   - Provenance: download one archive and run
     `gh attestation verify <archive> --owner schmitthub --signer-workflow schmitthub/clawker/.github/workflows/release-build.yml`.
     If cosign is installed, also do the checksum signature check in
     [the threat model](../../../docs/threat-model.mdx), "Verifying a release".
     A failure is a release defect: report it, and do not report the release
     as verified.
   - A tag with a prerelease part (`-rc.1`) gives a prerelease, which is not
     "Latest".

## Failures

| Where | Cause | Action |
| --- | --- | --- |
| `Validate request` | Run not from `main`, or tag not semver | Start again from `main` with a correct tag. |
| `Create release App token` | App variable or private key missing or wrong in the `release` environment | Report to the user. The user repairs the environment. |
| `Create tag` | Tag exists, or the App is not a bypass actor on the `releases` ruleset | Report to the user. Do not use a different credential. |
| `Release Publish` / `Validate` | Tag commit is not on `main` | Report to the user. |
| `Release Publish` / `Build` | Build, signing, or upload failure | Read the job log and find the release state for the tag: none, draft, or published. Source defect: correct it on `main` through a pull request, then release the next tag. Other failure, no release: the user uses "Re-run failed jobs". Other failure, draft release: the user deletes the draft, then uses "Re-run failed jobs". Published release: it is immutable and a re-run cannot change it; report the failed step to the user, and release the next tag if the release is not complete. |

A release tag is permanent. Do not ask to move or delete one; a release with a
defect gets a new tag with the next counter.
