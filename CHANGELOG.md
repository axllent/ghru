# Changelog

## [v2.3.0]

- Reject release asset names containing path components, which could write the download outside the temporary directory
- Fail when a release digest uses an unsupported algorithm instead of skipping verification
- Limit downloads and extracted archives to 2 GiB, and limit a download to the size declared by the release when available
- Require `https` for release downloads, including redirects
- Fix `IsNewerThan` modifying the tag of the release it is called on
- Fix tar and zip archives with a `./` root directory entry being rejected
- Fix a stale `<binary>.new` file corrupting the replacement binary
- Restore the original binary if replacing it fails
- Do not report an error when cleanup fails after the binary was replaced successfully
- Report a failed `chmod` when extracting tar archives
- Close the output file when a zip entry cannot be opened
- Accept single character owner and repository names
- Request 100 releases per page instead of 30
- Report release fetch failures as such, with a hint when the GitHub API rate limit may have been exceeded
- Report an invalid archive name template even when no releases are returned
- Compile the repository pattern and parse the archive name template once
- Add tests for the new behaviour
- Update Go dependencies

## [v2.2.3]

- Update IsNewerThan function to handle invalid semantic versions

## [v2.2.2]

- Refactor version comparison logic in Latest function
- Enhance test cases for upgrade scenarios

## [v2.2.1]

- Fix comparison logic to include releases equal to the current version
- Add tests for latest version comparison scenarios
- Ensure proper closure of temporary files in replaceFile function
- Ensure proper closure of files in extractArchive function
- Remove dead "tar.gz" switch in extractArchive function
- Refactor getTempDir function to eliminate global tempDir variable

## [v2.2.0]

- Add sha256 checksum validation for downloaded files
- Update Go version to 1.25.0 and update golang.org/x/mod dependency
- Improve error handling and validation in various functions
- Add comprehensive tests for configuration validation, tar extraction, zip extraction, and utility functions

## [v2.1.0]

- Update Github actions workflow to use latest versions of actions and add a test for gofmt
- Update dependabot configuration to check for updates semiannually instead of quarterly

## [v2.0.2]

- Update ArchiveName example in Config struct documentation

## [v2.0.1]

- Delete temporary directory after update

## [v2.0.0]

- Completely rewrite module (v2 is incompatible with v1)
- Multiple archive formats: `tar.gz`, `tgz`, `tar.bz2` & `zip`
- Archive name templating
- Use `golang.org/x/mod/semver` for semantic versioning
- Improve error handling

## [1.1.3]

- Bump version
- Bugfix with semver.Compare()

## [v1.1.2]

- Add godoc link
- Add GreaterThan function
- Add go mods
- Switch to axllent/semver

## [v1.0.0]

- Initial release
- Use masterminds/semver
