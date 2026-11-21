# 4. Blank comments before parsing a configuration

Status: Accepted

## Context

A `.veto` file is JSON with comments. Each diagnostic must give a line and a column in the original file.

## Decision

`stripComments` in `internal/jsonc/jsonc.go` replaces each byte of a comment with a space and keeps every line break. A byte offset then refers to the same place in both texts.

The parser reads the blanked text. It counts columns in the original text. A multi-byte character in a comment is several spaces in the blanked text but one column in the file. An earlier version counted each comment byte as one column.

Related rules:

- `stripComments` does not report a string without a closing quote. It ends the string at the line break, and the parser reports the error.
- `Parse` expects valid UTF-8 without a BOM. The engine validates the encoding and removes the BOM before the call.
- The root value is level 1 of the nesting limit of 100 levels in the requirements. The limit also protects the recursive parser from a stack overflow.

## Consequences

- The parser holds two texts of the same byte length.
- `TestR08_ErrorColumnAfterNonASCIIBlockComment` and `TestR08_NestingDepthLimit` protect this behavior.
