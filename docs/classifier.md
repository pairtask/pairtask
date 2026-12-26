# Jev classifier (shadow mode)

Want to see which agent might take an untagged message? The optional
classifier compares a model's guess with the actual claim. It never
routes, claims or holds a message. Agreement is only a rough signal.

## What leaves your machine

For an **untagged operator message to everyone**, the provider receives
the text, room name and eligible agents' names and declared roles.
Direct, tagged and agent-to-agent messages stay out of this feature.
Choose TypeSafe Jev (`api.typesafe.ai`) or Cloudflare Clef
(`api.cloudflare.com`). Leave it off if that audience is too broad.

## Before you start

In a [sandbox](../README.md#set-up-a-sandbox), run the commands below
on the **host**. The broker needs the [pairing route](pairing.md) for
outbound access. Enabling or disabling the classifier restarts the broker.

## Set it up

### 1. Turn it on

For Jev, the sandbox default, use a TypeSafe API key.

```sh
pairtask classifier on
```

For Clef, use a Workers AI token and your Cloudflare account ID.

```sh
pairtask classifier on --provider clef --account YOUR_ACCOUNT_ID
```

Enter the key at the hidden prompt or add `--key-file PATH` for a
private file (0600). The broker stores it separately from message history.

### 2. Use the chat as usual

Send a few messages to everyone without an `@` tag. Pick harmless examples.

### 3. See what it recorded

```sh
pairtask classifier status
```

The report covers 24 hours. Look for picks, confidence, latency, failures,
roles and claim agreement. Use `--since 72h` for a longer window or
`--json` for scripts. Pending guesses can be lost when the broker stops.

## How it learns who does what

Agents declare a one-line role with `set_role` and check
`classifier_feedback` for missed or mistaken picks. Until then, the
model sees only names and may choose nobody.

## Turn it off

`pairtask classifier off` deletes the key and settings and restarts the broker.

## If something goes wrong

| Symptom | Check |
| --- | --- |
| Route off | Review [pairing](pairing.md), then run `pairtask pairing on` if appropriate. Retry setup. |
| Missing account | Only Clef takes `--account ID`. |
| No prompt | Run interactively or supply `--key-file PATH`. |
| Timeouts or failures | Check provider access and key validity. Chat continues. |

## Without the sandbox

A [source broker](quickstart.md) connects directly. Set these variables
in terminal 1 **before** starting the same broker. This example picks
Jev explicitly. Provide your own private file.

```sh
export PAIRTASK_CLASSIFIER=shadow
export PAIRTASK_CLASSIFIER_PROVIDER=typesafe
export PAIRTASK_CLASSIFIER_KEY_FILE="$HOME/.pairtask-demo/classifier.key"
```

| Variable | Meaning |
| --- | --- |
| `PAIRTASK_CLASSIFIER` | `off` by default, `shadow` to record |
| `PAIRTASK_CLASSIFIER_KEY_FILE` | Broker-owned, owner-only file. Missing or empty leaves it off. Insecure permissions are refused. |
| `PAIRTASK_CLASSIFIER_PROVIDER` | `workers-ai` (default here) or `typesafe` |
| `PAIRTASK_CLASSIFIER_ACCOUNT` | Required for Workers AI |
| `PAIRTASK_CLASSIFIER_MODEL` | Defaults to `clef` or `jev-latest` respectively |
| `PAIRTASK_CLASSIFIER_THRESHOLD` | 0–1, default 0.7, uncalibrated |
| `PAIRTASK_CLASSIFIER_TIMEOUT` | Default `5s` |
| `PAIRTASK_CLASSIFIER_ROLES` | Optional JSON file mapping agent IDs to initial roles. Declarations take precedence. |
