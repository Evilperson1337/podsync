# Finding a repeated intro or outro

Many shows open or close with the same jingle or music bed. Podsync can find that audio for you by comparing a show's recent episodes, extract it as a candidate signature clip, and suggest a trim rule for it. You review the result and confirm it on real episodes before anything is trimmed.

This builds on [signature rules](audio_signature_detection.md), which trim episodes by looking for a known clip. Finding the clip is the hard part, so this feature does it from your own downloads instead of asking you to cut one by hand.

## Using it

1. Open **Processing** in the admin interface and choose the show.
2. In **Find a repeated intro or outro**, select **Find intro** or **Find outro**. It takes a few seconds.
3. Read the result:
   - the clip's length and the position it was taken from;
   - a table of the compared episodes, showing which contain the clip, where it starts and how closely it matches (1.00 is identical);
   - a suggested action.
4. Listen to the result (see below), then select **Use this clip**. The clip and its suggested action are filled into the rule form below.
5. Confirm it before saving: **Check** it on an episode or **Scan** every downloaded episode. Matches show where the clip was found and how much would be removed.
6. If the results look right, **Add as rule for this show**. New downloads of the show are then trimmed with it.

Nothing is trimmed, and no rule is added, until step 6. The only change made by Find is one new clip file in the show's signatures directory.

### Suggested actions

| Kind | Action | Effect |
|---|---|---|
| Intro | `cut_before` | Removes everything before the end of the clip, including the clip. |
| Outro | `cut_after` | Removes everything from the start of the clip to the end of the episode. |

Change the action in the form if you want something else, for example `remove_segment` to remove only the clip itself.

### Listening to the result

Confirm by ear before you use a clip. A player appears at the top of the Processing page:

- **▶ Play the clip** plays the extracted clip as stored, to judge where it starts and ends.
- **▶ Play** on an episode row plays the section where the clip was found in that episode, with three seconds of that episode on either side. The note above the player tells you where the detected section begins within what you hear, so you can check that the clip lines up with the jingle in every episode and does not run into spoken content.
- **▶ Play** next to the clip selector plays whichever clip is selected, including ones you uploaded.
- Each match listed by **Check** and **Scan** has a **▶ Play** button too, so detections from any clip can be verified the same way.

The player supports seeking. Episode previews are rendered from the stored media on demand (at most 90 seconds at a time), so they need local storage; if one cannot load, the player says so.

## Requirements

- At least **three** downloaded episodes of the show with stored media.
- **Local storage.** The finder reads the stored media files, so it does not work with S3 storage.
- A signatures root. This is where clips are stored; see `[signatures]` in the configuration. If none is configured the feature reports that there is nowhere to store a clip.
- `ffmpeg`, which Podsync already requires for trimming.

The newest downloaded episodes are compared, six by default and at most twelve. More episodes make the result more reliable and take longer.

## How it works

For each episode, Podsync decodes a two minute window (the first two minutes for an intro, the last two for an outro) and reduces it to a loudness envelope, the same representation signature detection uses.

It then uses each episode in turn as a reference:

1. The reference's window is cut into four second pieces, one second apart.
2. Each piece is searched for in every other episode's window by normalized correlation. A piece counts as found at a score of 0.75 or better.
3. Consecutive pieces found at a consistent position in at least two other episodes are joined into one span.
4. The span is trimmed to the frames where the episodes actually agree, measured over a one second window. This matters: a piece that only partly overlaps the jingle can still match, and without this step the clip would run past the jingle by a few seconds, which would cut real content once used as a rule.
5. The best span (most episodes, then longest) is kept. Spans shorter than four seconds or longer than 45 seconds are not reported.

The span is cut from the reference episode as a mono 22.05 kHz WAV named `learned-<kind>-<timestamp>.wav` in the show's signatures directory, the same place and format as an uploaded clip.

Because it matches the shape of the audio, it finds clips that are the **same in every episode**.

## What it will not find

- A spoken opening that differs each time, such as a host greeting. Only repeated audio matches.
- A jingle with a voice talking over it, if the voice is different in each episode. The match may be weak or missed.
- A clip that is already gone from the stored files, for example because the episode was trimmed with a rule when it was downloaded. Find it from episodes processed before the rule existed, or from untrimmed ones.
- Repeated clips in the middle of an episode, such as ad break stingers. Only the start and end are searched. For those, upload a clip and use `max_matches` on the rule.

If nothing repeats, the page says so rather than guessing.

## Tips

- If the result includes too little or too much, [cut the clip by hand](admin.md#cutting-a-clip-by-hand) from an episode, or upload your own; Find is a starting point.
- If an episode that should match is reported **Not found**, it may open differently (a cold open before the jingle, or a different version of the jingle). A clip found in most episodes is still usable.
- Run **Scan** before adding the rule. It lists every downloaded episode where the clip is found, so you can see anything unexpected before new downloads depend on it.
- Unwanted candidates stay in the signatures directory. Delete the `learned-*.wav` files you do not use.

## API

`POST /api/feeds/{id}/learn-clip`, an admin API call that requires the `X-Podsync-Admin` header like other state-changing calls.

Request:

```json
{ "kind": "intro", "episodes": 6 }
```

`kind` is `intro` or `outro`. `episodes` is optional (default 6, at most 12).

Response:

```json
{
  "kind": "intro",
  "file": "learned-intro-20261003-202333.wav",
  "start": 0.0,
  "end": 8.5,
  "reference_episode": "dQw4w9WgXcQ",
  "score": 0.97,
  "support": 3,
  "compared": 5,
  "episodes": [
    { "episode_id": "dQw4w9WgXcQ", "title": "Building for the Fediverse", "found": true, "start": 0.0, "score": 1.0 }
  ],
  "rule": { "file": "learned-intro-20261003-202333.wav", "action": "cut_before" }
}
```

`start` and `end` are seconds in the reference episode's stored media. `support` counts the other episodes the clip was found in, so the clip is present in `support + 1` of `compared` episodes. Each entry in `episodes` gives where the clip starts in that episode's stored media.

| Status | Meaning |
|---|---|
| 200 | A clip was found and written. |
| 404 | The feed does not exist. |
| 422 | Not enough downloaded episodes, no signatures root, a bad `kind`, or no audio repeats across the compared episodes. |
| 500 | Decoding or extraction failed. |

The endpoint is available only when signature tools are, that is when the admin interface can edit configuration and files.

Cutting a clip by hand uses these calls (all need local storage):

- `GET /api/feeds/{id}/episodes/{episode}/waveform` returns the whole-episode outline (`start` 0, `duration`, `peaks`). Adding `?start=<s>&duration=<s>&points=<n>` returns a detailed outline of just that range (at most 30 minutes, up to 6000 points) for zooming.
- `POST /api/feeds/{id}/clips` with `{"episode_id": "...", "start": 12.25, "end": 20.5, "name": "intro", "replace": false}` saves that range as `<name>.wav` (mono 22.05 kHz) in the show's signatures directory and returns `{name, size, modified_at, start, end}` with status 201. It returns 409 if the name exists and `replace` is false, and 400 for an invalid name, a range under 0.5 s or over 120 s, a start past the end of the episode, or a name with path characters.

- `GET /api/feeds/{id}/episodes/{episode}/media` serves the stored episode file itself, with range support, so the browser can play and seek through the whole episode.

Two more read-only calls serve short pieces of audio for listening:

- `GET /api/feeds/{id}/episodes/{episode}/audio?start=<seconds>&duration=<seconds>` returns that section of the episode's stored media as mono 22.05 kHz WAV, with range support so the browser can seek. `duration` is capped at 90 seconds. It returns 400 for missing or invalid times, 404 when the episode has no media on local storage.
- `GET /api/feeds/{id}/signatures/{name}/audio` returns a stored signature clip. Only a plain file name inside the show's signatures directory is accepted; anything else returns 400.

## Related

- [Audio signature detection](audio_signature_detection.md): how signature rules and clips work.
- [Admin interface](admin.md): the Processing page and the per-episode skip-segments page.
- [SponsorBlock](sponsorblock.md) and [silence shortening](silence.md): the other skip sources that share the same trim plan.
