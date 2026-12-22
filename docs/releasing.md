# Make a release

For maintainers. A release is a tag, a run of the Release workflow, and a click on "Publish".

1. **Check.** Run `make test race lint docs`, and look at the CI run on `main`. Linux, macOS and Windows must pass.
2. **Update the advisories.** Review `internal/advisory/data/advisories.json` and its date.
3. **Write the change log.** In [CHANGELOG.md](../CHANGELOG.md), move "Unreleased" to the new version and add the date.
4. **Practice.** `make snapshot` builds every archive and package in `dist/`, and publishes nothing.
5. **Tag.** `git tag -s v0.1.0 -m "Fineprint 0.1.0"`, then push the tag.
6. **Build.** The tag starts the Release workflow. It tests, builds, signs with Sigstore, adds the SBOM and the SLSA provenance, and makes a **draft** release.
7. **Try the draft.** Download one archive for each system, check it with the commands in the README, and run `fineprint demo --fix`.
8. **Publish.** The install scripts use the newest published release, so they work from this moment. Run both of them once.

Something is wrong after you publish? Do not replace the files. Fix it and release the next version.

Homebrew: when the repository `threeum-cloud/homebrew-tap` and the secret `TAP_GITHUB_TOKEN` exist, the workflow also updates the tap. Publish the draft directly after that, because the tap points to its files.
