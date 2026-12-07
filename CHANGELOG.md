# Changelog

All notable changes to this project will be documented in this file.

The format is based on "Keep a Changelog" and aims to make it easy for
contributors and users to follow meaningful changes over time.

Unreleased
----------

### Added
- Show pfSense package update counts, affected versions, and the last successful check in the dashboard, including an explicit warning for stale results.
- Monitor installed pfSense packages and available updates via the read-only REST API, exposing versions, counts, and the last successful check through the device API and Socket.IO.
- Report package polling failures independently of system metrics while retaining the last successful result.
- Check npm production and development dependencies for known vulnerabilities on pushes, pull requests, and a weekly schedule.

Example entry
-------------
```markdown
### Fixed
- Prevent crash when X is missing on startup (PR #123)
```
