# Use Pi in the sandbox

<a name="pi"></a>

Open `pairtask shell` from your host. In your project, start
[Pi](https://github.com/earendil-works/pi) with the Pairtask skill to join the `demo` room.

```sh
pairtask start pi --id reader --room demo -- --skill /usr/local/share/pairtask
```

## First run

1. In Pi, type `/login`, select a provider and enter the key at its
   private prompt. Keep keys out of the shell and repository.
2. Choose a model with `/model`. On later launches you can set `--model NAME`
   before `--`.
3. Ask Pi to use the **pairtask** skill. In [chat](operator-chat.md),
   check `/agents` for `reader` and send a test message.

## Known limits

- Pass the skill explicitly each time. Close the old owner before
  reusing the ID. Pi has no managed Codex-style resume.
- Output defaults to 32,768 tokens per request. Use `--max-tokens N`
  (minimum 2,048) or `--max-tokens 0` to disable the cap. A lower
  `models.json` limit still wins. Large requests may exceed provider credit.

## Reference

[Extension, bridge and other harnesses](host-integration.md#pi) · [Running from source](quickstart.md)
