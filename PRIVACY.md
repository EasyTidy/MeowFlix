# Privacy Policy

MeowFlix is a self-hosted, open-source application. It does not operate a
central server and does not collect, transmit or sell personal data.

- Configuration, library index and Trakt OAuth tokens are stored locally on
  the user's own device in the MeowFlix database.
- When the user connects Trakt, MeowFlix exchanges OAuth tokens directly with
  Trakt and reads/writes only the signed-in user's own Trakt data (watched
  history, playback progress, ratings and check-ins).
- Tokens are sent only to Trakt's API endpoints and are never shared with any
  third party.
- The user can disconnect Trakt at any time, which removes the stored tokens
  from the local database.
- TMDB is contacted to fetch movie and show metadata when the user scrapes a
  library.
