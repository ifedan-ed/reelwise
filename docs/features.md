# Features

What people find on the website. The iPhone, Android and TV apps show most of the same; [Apps and Kodi](devices.md) lists what each has.

## Home

- Three tabs: For You, Movies and Shows, each with a carousel of titles at the top.
- Rows such as Up next, Recently added, your watchlist, trending, coming soon, streaming services, "Because you watched" and, with an AI endpoint set up, "Picked for you".
- Profile → Home rows: switch rows on and off and put them in your order, per tab. Reset this tab or Reset all goes back to the default rows.
- Any list can be shown on Home as a row of its own.
- Every row has See all.

## Up next

- Films and episodes you stopped part way, wherever you watched them: here, in an app, or in Jellyfin, Infuse or Kodi when they report to Reelwise.
- The next episode of every show you are watching. A new episode comes to the front with a New mark on the day it airs in your time zone.
- An episode that isn't in the library can be requested from its card, and plays from it once it arrives.
- At the end of a film the player closes and Home shows. At the end of an episode the next one is offered. A film watched again is recorded again.

## Discover

- Movies or Shows, sorted by Most popular, Highest rated, Newest or Box office.
- Filters for genre, streaming service, decade and TMDB rating.
- Save as list keeps the filters as a smart list that updates itself, which can go on Home.

## Search

- By title, by person, or by a described plot ("the one where a robot sings to sleeping passengers").
- All, Movies or Shows; results in your library first; Show more for the next page.
- Spelling fixes: "Showing results for ...".
- Your last searches, kept in your browser.
- With an AI endpoint set up, a longer description that matches nothing closely gets a Best guess with the reason for it.

## Title, season and person pages

- Scores from Reelwise's own ratings, TMDB, IMDb, and (with MDBList) Rotten Tomatoes, Metacritic, Letterboxd and Trakt.
- The trailer, links to IMDb and TMDB, where it is streaming, the cast, the rest of a film's collection, and More like this.
- Where you stopped, and the next episode's air date.
- Everyone's ratings and comments on this Reelwise.
- Request, when Radarr or Sonarr is set up ([Requests](requests.md)).
- Season pages: tick episodes watched, heart them and rate them one by one.
- Person pages with their films and shows.

## Your diary

- Rate from 1 to 10 with a short comment. For a film you watched lately and haven't rated, a "Rate it" bar asks for a rating; close it and it doesn't ask about that film again.
- Mark something watched just now, yesterday or on a day you pick. Watched again adds a rewatch; each watch can be removed on its own.
- History, by month, for movies or episodes, with where each watch came from.
- Watchlist, Favorites and Ratings, each a page of its own, and your top rated.

## Lists

- Your own lists: make, rename, sort, delete, and add titles from any title page.
- Lists shared on the install and lists from MDBList, which anyone can star, copy to their own lists or show on Home.
- MDBList: browse the top lists, search them or paste a link, and add one. Added lists sync every night, or with Sync with MDBList now.
- Smart lists, saved from Discover.

## The player

- Plays the file as it is, remuxed or converted, with a Quality choice to save data ([media libraries](self-hosting.md#5-media-libraries)).
- Audio and subtitle tracks, styled subtitles, subtitle delay and size, Download subtitles ([subtitles online](jellyfin.md#subtitles-online)).
- Speed, chapters, picture fit (fit, fill, stretch or zoom), picture in picture, and the time it ends.
- Skip intro, recap, credits and preview where the file or Jellyfin marks them; Resume or Start over; the next episode.
- Keyboard shortcuts, and a double tap on either side of a phone screen to jump 10 seconds.
- Subtitles chosen for you: in Profile → Subtitles, your language and when they show (Off, Forced and foreign audio, or Always). A subtitle you pick for a title is used next time on any device, and for a show it carries to the next episode.
- Delivery: the website and the Android apps play the file as it is when they decode it; the iPhone and Apple TV apps, and the rest, get HLS with the streams copied into segments that start on keyframes; the picture is encoded again only when the player can't decode it or a lower Quality is picked ([how a film reaches each player](self-hosting.md#how-a-film-reaches-each-player)).
- Subtitles as WebVTT (text) or ASS (styled), drawn by the player; picture subtitles (PGS, VobSub) only in the Android app, never burnt into the video.

## Emails

Profile → Emails, each switched on or off:

- a weekly digest on Mondays,
- a month in review on the 1st,
- a year in review on 1 January.

Preview the last one, or Send it to me now. A grown-up's profile can send its emails to its own address. Every email has a link to turn it off. They need SMTP set up ([configuration](configuration.md#optional-services)).

## Profile

- Your numbers: films, hours and episodes watched, this year, ratings and watchlist.
- Recently watched and your requests.
- Profiles, Subtitles, Emails, Time zone, Home rows, Jellyfin, Kodi and other players, Sign in a TV, and Password and signing out.
- Download my data: everything Reelwise keeps for you, as one JSON file.
- For admins: Libraries, Rescan Jellyfin library, Sync MDBList lists now, and a note at the top when something Reelwise does by itself went wrong.

The website can be installed as an app from the browser's menu.
