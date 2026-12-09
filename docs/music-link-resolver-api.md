# Music link resolver API

## `POST /api/resolve`

Send `Content-Type: application/json` and `{"url":"https://music.youtube.com/watch?v=dQw4w9WgXcQ"}`. If the user provided an owned resolver link, extract its `url` parameter first. The external URL can be up to 2,048 bytes. Web clients must be on an allowed origin.

The successful response has these fields.

| Field | Type | Meaning |
| --- | --- | --- |
| `provider` | `spotify`, `apple_music`, `youtube_music` | Original catalog |
| `kind` | `track`, `album`, `playlist`, `artist`, `search` | Resource type. Artist and search are native YouTube resources |
| `id` | string | Original provider ID or native search text |
| `canonicalUrl` | string | Validated URL stripped of unrelated query parameters |
| `storefront` | optional string | Apple Music storefront |
| `browseId` | optional string | Native YouTube Music collection or artist ID |
| `status` | `resolved`, `partial`, `unavailable` | Metadata outcome. A native ID can remain usable without metadata |
| `reason` | optional string | `not_found`, `unconfigured`, `rate_limited` or `upstream` |
| `metadata` | optional object | `title`, with optional `primaryArtist`, `featuredArtists` (strings), `album`, `durationMs`, `releaseYear`, `isrc`, `artworkUrl` and `version` |
| `query` | string | Source title and lead artist or the title alone. Empty when there is no source text |

Canonical forms cover Spotify tracks, albums and playlists, Apple Music song and album links (including album links with `?i=`) and playlists, and native YouTube Music video, album, playlist, artist and search links. YouTube and `youtu.be` video aliases resolve against the same catalog. Use full provider URLs when a shortener needs an external redirect.

## `POST /api/resolve/match`

Send `kind`, `metadata` in the normalized form above, and `candidates`. The client can send up to 40 candidates from the existing YouTube Music engine. Each candidate has an `id`, `title` and, when known, `primaryArtist`, `featuredArtists`, `album`, `durationMs`, `isrc`, `version` and `official` (boolean). Use `official` only when the engine explicitly identifies an official version.

The response contains `outcome` (`exact`, `ambiguous` or `fallback`), optional `matchId` for an exact match, and ordered `candidates` with `id`, `score` from 0–100 and `version`. Translate the IDs back to the native objects returned by the engine. The complete search remains available if a candidate cannot be ranked or the match request fails.

Invalid or unsupported links and invalid match inputs return HTTP 422 and a JSON `error` and `message`. Use JSON to avoid HTTP 415. The service limits request bodies to 8 KiB for metadata or 48 KiB for scoring. Requests over the per-IP limit return HTTP 429 and `Retry-After`. A catalog failure at the resolve step returns the recognized resource with its metadata status so clients can fall back to search. Client requests should use a timeout.
