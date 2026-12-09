# Music link resolver architecture

## Request flow

1. Android receives a URL through its existing intent relay or Search. The web uses the existing shell and a `/resolve` page. Both accept an external link wrapped as `https://bitchord.in/resolve?url=<percent-encoded-provider-url>`. `q` is an optional user-supplied search hint. Android also accepts `bitchord://resolve?url=…`.
2. The Go resolver validates the provider host and resource ID, removes tracking parameters, retrieves normalized metadata from a fixed provider endpoint and caches the result by resource identity. Concurrent requests for the same identity share a lookup. Provider rate limits and metadata failures are represented explicitly.
3. For YouTube Music links, use the native video or browse ID with BitChord's existing engine. For other providers, use normalized title and artist to search that engine. Send the compact candidate facts to the Go scorer. The clients retain the native objects and use the returned IDs to navigate or play.
4. Exact tracks use the existing on-demand queue entry and player. Link autoplay is a client setting. Inconclusive matches take the same search route as normal search with the original query and ranked options. The player and current queue stay available while the user searches. If the search or scoring request fails, keep the field editable for search or retry.

Spotify and Apple Music albums and playlists can lead to a confidently identified YouTube Music collection or a search by collection name and creator. Private or provider-specific playlists may have no counterpart. YouTube Music album, playlist and artist browse links use the native page. The resolver retains source metadata for matching and fallback. Playback rows use the matched engine's metadata and artwork.

## Backend configuration

Deploy the resolver with the existing Go service. In production, set secrets in the hosting environment or the service's private environment file. The server's log records provider, resource type and upstream error category. The in-memory cache holds up to 1,024 lookups per instance. Successful metadata is cached for 15 minutes and catalog misses for one minute. An upstream rate limit pauses requests to that API host for `Retry-After`, or 30 seconds if the provider omits it. [Backend deployment instructions](../backend/README.md)

| Server variable | Default | Use |
| --- | --- | --- |
| `RESOLVER_SPOTIFY_CLIENT_ID`, `RESOLVER_SPOTIFY_CLIENT_SECRET` | Empty | Spotify Web API Client Credentials flow. Use an app with access to the required catalog endpoints and authorization for this use case. |
| `RESOLVER_SPOTIFY_MARKET` | `US` | Two-letter market for Spotify catalog results. |
| `RESOLVER_SPOTIFY_OEMBED` | `false` | Enables public oEmbed as a title-only fallback for authorized deployments. Autoplay requires recording evidence beyond that title. |
| `RESOLVER_APPLE_DEVELOPER_TOKEN` | Empty | Apple Music developer JWT issued with a MusicKit private key. Rotate the JWT before expiry and keep the signing key in your secret store. |
| `RESOLVER_APPLE_LOOKUP` | `true` | Apple's public lookup service can identify songs and albums by catalog ID when Apple Music metadata is unavailable. The fallback uses catalog text and duration. Apple Music playlists need a developer token. |
| `RESOLVER_YOUTUBE_API_KEY` | Empty | Optional key restricted to YouTube Data API v3 for server metadata. Native IDs still resolve in the client through the existing engine when this key is absent. |
| `RESOLVER_RATE_PER_MINUTE` | `30` | Requests per client IP shared by both routes. |
| `JAM_ALLOWED_ORIGINS` | Empty | Comma-separated web origins, including `https://bitchord.in` for the production web app. Add `http://localhost:5173` for local web development. |

## Web deployment

- Deploy the existing SPA and serve `/resolve` through its HTML fallback. Publish `/.well-known/assetlinks.json` as static JSON over HTTPS. The repository uses the production certificate already published by the Listen Together invite host. Verify the fingerprint of the APK that will handle resolver links. Update the association if the signer changes. [Resolver association](../web/app/public/.well-known/assetlinks.json) · [Existing production association](https://bitchord.kushagrasingh.in/.well-known/assetlinks.json)
- Set `VITE_MUSIC_RESOLVER_API_URL` if the resolver is hosted at a different base origin than `VITE_PARTY_SERVER_URL`. Web discovery and playback use the existing browser companion extension or the desktop bridge. A browser can require a separate Play gesture, which the matched result provides.
- Share links such as `https://bitchord.in/resolve?url=https%3A%2F%2Fmusic.youtube.com%2Fwatch%3Fv%3DdQw4w9WgXcQ`. Add `q` when you also know the song title and artist and want to supply a backup search query.

## Android configuration

- The build defaults to `https://api.bitchord.kushagrasingh.in`. To use another Go deployment, set its HTTPS base origin as `MUSIC_RESOLVER_API_URL` in `local.properties` or the build environment. The packaged value is a public address.
- When the resolver API is unavailable, Android looks up Apple Music songs and albums through Apple's public lookup and obtains Spotify titles through oEmbed. Spotify share captions can supply additional search words. Local matching requires an unambiguous original audio track with an exact title and lead artist and a compatible duration for autoplay. Apple Music playlists still need the catalog API for metadata. A valid resolver API response takes precedence.
- On Android 12+, the owned resolver domain can open directly when App Links verification succeeds and the user allows supported links. Check **Settings → Apps → BitChord → Open by default** (the names vary by device). Fresh installs, developer signatures and custom hosts need the corresponding package name and public certificate fingerprint in the served association. Each Android signing identity should have its own association entry. Custom host builds also need the HTTPS host in the manifest. Older Android releases can require verification of all app-link hosts.
- Spotify, Apple Music and YouTube control verification on their own domains. On versions and devices that offer a choice, enable the relevant links for BitChord under **Open by default** and check the provider app's link defaults. A sender may also keep links inside its own browser. Use **Share → BitChord**, paste into BitChord Search, or open the owned resolver URL when Android routes a third-party tap elsewhere. `bitchord://resolve?url=…` is available for explicit app launch where custom schemes are allowed.
- Google Search's **Listen** action for Spotify can open Google Play directly. Share a Spotify link to BitChord or paste it into BitChord Search to exercise the resolver.
- Verify a release installation with `adb shell pm verify-app-links --re-verify com.music.bitchord` and `adb shell pm get-app-links com.music.bitchord`. Then tap a hosted resolver URL from another app. A package-targeted `ACTION_VIEW` or `ACTION_SEND` is useful for testing intent handling independently of Android's domain choice. [Android App Links](https://developer.android.com/training/app-links)

## Verification

Run `go test -race ./...`, `go vet ./...` and `go build ./...` from `backend`. Run `pnpm typecheck`, `pnpm test` and `pnpm build` from `web` with the configured public backend origin. The web route tests exercise the existing search UI and player handoff with catalog fixtures.

Use `./gradlew :app:testDevDebugUnitTest :app:lintDevDebug :app:assembleDevDebug` for Android. With a device attached, use `./gradlew :app:connectedDevDebugAndroidTest` for the intent tests. Check an exact link, a link that opens alternatives, a pasted URL and a share from another app. Verify that the search query stays editable and the queue stays available.

## iOS integration

A future iOS client can reuse both endpoints and the HTTPS URL format. Associate `bitchord.in` through Associated Domains and `apple-app-site-association`, scope the association to `/resolve`, and hand content from a Share extension to the same resolver. [Apple Associated Domains](https://developer.apple.com/documentation/xcode/supporting-associated-domains)

## Playback and provider policy

The resolver retrieves catalog metadata and hands an existing engine ID to the current player. Spotify's developer policy restricts services integrated with another service's streams or content. It requires Spotify Marks and a link to the applicable Spotify resource when displaying Spotify content. Keep Spotify metadata access disabled unless the deployment has authorization for the intended use. Review Apple's content terms for the API and the existing YouTube discovery and playback implementations against YouTube's terms before production use. API credentials grant the permitted catalog operations. Playback rights and platform policy are governed separately.

[Spotify Developer Policy](https://developer.spotify.com/policy) · [Apple Music API](https://developer.apple.com/documentation/applemusicapi/) · [Apple Search and Lookup API terms](https://performance-partners.apple.com/resources/documentation/itunes-store-web-service-search-api/) · [YouTube API Services Developer Policies](https://developers.google.com/youtube/terms/developer-policies)
