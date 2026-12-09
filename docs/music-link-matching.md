# Music link matching specification

The clients search BitChord's existing YouTube Music engine with the source title and lead artist. Track searches include catalog songs and video results. Scores use only facts provided by the catalogs. The result classifies versions as `original`, `official_audio`, `music_video`, `live`, `remix`, `cover`, `acoustic` or `other`. Keep covers, performances, remixes and other alternates available for manual playback even when their score is lower.

## Title and credit comparison

The scorer folds case and full-width ASCII, treats punctuation and whitespace consistently and keeps letters, digits and diacritics from the original script. It recognizes packaging such as `[Official Audio]`, quoted soundtrack attribution and an artist name at the start of an upload title. Unrecognized subtitles and part numbers remain part of the title. Featured credits can come from the catalog or an explicit title label.

A take keeps its complete normalized label. Two named remixes or live performances with different labels remain separate choices. An explicitly marked album such as `Live at Wembley` supplies version evidence when the track title has none. Unlabeled performances and unverified uploads stay subject to the evidence supplied by the search engine.

## Track scores

| Evidence | Points |
| --- | ---: |
| Equal normalized title | 45 |
| One related title contains the other as whole words | 25 |
| Equal lead artist | 30 |
| Shared credit without an equal lead artist | 12 |
| All known featured credits corroborated | 4 |
| Some known featured credits corroborated | 2 |
| Equal album name | 6 |
| Different known album name | −3 |
| Known duration difference of at most 3, 10 or 20 seconds | 12, 8 or 4 |
| Identified official audio | 3 |
| Identified official video | 1 |
| Equal valid ISRC with consistent take and duration | 100 total |

Automatic track selection requires at least 75 points. The scorer checks recording identity using an equal title and lead artist or a valid shared ISRC. The take must agree. A conflicting valid ISRC, a different take or a material runtime difference disqualifies automatic selection. If both durations are known, the maximum difference is 12 seconds for audio and ordinary videos and 30 seconds for identified official videos. Ordinary videos and disjoint known featured credits require a shared ISRC to qualify.

Ineligible tracks score at most 74. A metadata match without a shared ISRC scores at most 94, so a recording identified by ISRC takes precedence. Eligible runners-up within five points lead to user choice. Duplicate IDs keep their strongest evidence and equal scores retain search order. Empty results leave the original query visible and editable.

## Collection scores

Albums and playlists score 85 for an equal name and credited artist or owner. An equal name alone scores 60. Artist pages score 85 for an equal name. Near names without full identity can score 30. The same ambiguity rule applies. Native YouTube collection and artist links open by ID. A matched collection opens its detail page through the existing navigation.

The editable fallback query keeps the source title and lead artist. Normalization applies to comparison only. If the provider supplies incomplete credits, an explicit user hint takes precedence over the title alone. A hint may guide search and stays separate from the evidence for automatic playback.
