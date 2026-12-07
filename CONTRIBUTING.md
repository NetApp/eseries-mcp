# Contributing

Thank you for contributing to E-Series-MCP! 🎉

## Creating a Pull Request

1. Search [existing issues](https://github.com/NetApp/eseries-mcp/issues) or [open an issue](https://github.com/NetApp/eseries-mcp/issues/new) describing the bug or feature request.
2. Share a brief proposal in the issue and say that you plan to open a pull request. Consider waiting for feedback before starting implementation.
3. Sign and submit NetApp's [Corporate Contributor License Agreement (CCLA)](https://netapp.tap.thinksmart.com/prod/Portal/ShowWorkFlow/AnonymousEmbed/3d2f3aa5-9161-4970-997d-e482b0b033fa). Enter `NetApp/eseries-mcp` or `https://github.com/NetApp/eseries-mcp` for the **Project Name**.
4. Open a pull request with the relevant tests and documentation. Offline checks run in GitHub Actions. For changes that affect array behavior, request live smoke of the pull request's image artifact before merge and record the result on the pull request. See [Integration Tests](integration/test/README.md).

**NetApp cannot review the pull request or its code unless the CCLA is on file with NetApp Legal.**

## E-Series-MCP Team's Commitment

The team considers how a change fits current architecture and plans, how it affects different E-Series and EF-Series configurations, and whether it has enough test coverage. We cannot promise to merge every contribution or commit to a review timeline.

## Changelog

We use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/#summary) to help assemble and curate the [changelog](CHANGELOG.md). GitHub Actions check commit messages and pull request titles, and build the container image. Live array smoke uses that pull request image on hardware the author or reviewer supplies. Publishing an image, chart, or docs site is a separate manual workflow.

### Commit Message

```text
<type>: <description>

[optional body]

[optional footer(s)]
```

Use one of `build`, `chore`, `ci`, `doc`, `feat`, `fix`, `perf`, `refactor`, `revert`, `style`, or `test`. For example: `doc: clarify SANtricity authentication`.