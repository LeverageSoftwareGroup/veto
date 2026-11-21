# 2. Map offsets to positions in one pass

Status: Accepted

## Context

Each finding and each configuration value needs a line and a column. Columns count code points, so a column needs a count of the characters from the line start.

A count from the line start for each offset costs the length of the line each time. One long line with many findings then costs the square of its length.

## Decision

`positioner` in `internal/engine/engine.go` keeps its previous result: the line index, the byte offset, and the column. When the next offset is on the same line and is not before the previous offset, the count continues from the previous result.

`parser.pos` in `internal/jsonc/jsonc.go` uses the same method for configuration values.

- A stored column of 0 means that no previous result exists. A real column is at least 1.
- The engine stores the column before the CRLF adjustment. The adjustment applies to the returned position only.

## Consequences

- Ascending offsets cost one pass over the text.
- Offsets in a different order stay correct. They count from the line start again.
