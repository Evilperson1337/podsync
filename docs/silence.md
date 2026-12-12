# Silence shortening

Podsync can shorten long silences in a feed's episodes while it processes them. Each silence of at least `min_seconds` is cut down to `keep_seconds` on either side, so speech is never clipped and the pause stays natural. The cuts join the same trim plan as SponsorBlock segments and signature rules, applied in one pass.

```toml
[feeds.myshow.silence]
enabled = true
min_seconds = 5      # only silences at least this long are shortened (default 5)
threshold_db = -40   # audio quieter than this counts as silence (default -40)
keep_seconds = 0.5   # silence kept on each side of a cut (default 0.5)
```

An 8 second silence with the defaults becomes 1 second. Silences too short to cut once the kept padding is taken off are left alone.

Notes:

- Detection uses `ffmpeg`'s `silencedetect` filter and decodes the whole episode, which adds processing time.
- Each cut is a separate pass, so at most the 200 longest silences are cut per episode.
- Raise `threshold_db` toward `-30` for noisy recordings where the "silence" has background hum; lower it toward `-50` for very clean ones.
- Silence is detected while an episode is processed, not on demand. The episode's skip-segments page in the admin interface shows what was found when it was last processed; use **Reprocess episode** to apply changed settings to an existing episode.
