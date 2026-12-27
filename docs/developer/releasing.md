# Releasing

This file explains how to publish a release.

## Versions

- Releases are `vMAJOR.MINOR.PATCH` tags on `main` (e.g., `v0.15.0`).

- sonda is a prototype: a release may break compatibility, and the
  commit messages mark the breaking changes (e.g., `fix(serve)!:`).

- The Debian package derives its version from the last tag (see
  [debian](../design/debian.md)).

## Publishing a Release

1. Generate the release notes, before tagging:

   ```sh
   ./scripts/changelog.bash > /tmp/notes.md
   ```

   The script lists the commits since the last tag, so after tagging
   it would list nothing.

2. Create a signed tag and push it:

   ```sh
   git tag -s v0.16.0 -m "bassosimone/sonda v0.16.0"
   git push origin v0.16.0
   ```

3. Create a GitHub release for the tag, using the notes from step 1
   as the description.
