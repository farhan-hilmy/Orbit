# Entropy

[Entropy](https://farhan-hilmy.github.io/Entropy/) runs resilience experiments:
it breaks a service's dependencies on purpose and checks how the service copes.
It was the first real application connected to Orbit.

The integration is a small forwarder in `integrations/entropy`. It reads runs
from Entropy's local API and sends them to Orbit through the [Go SDK](../sdk-go.md).
Orbit's core contains no Entropy-specific code: Entropy is an application like
any other.

```
Entropy  ── GET /api/runs ──►  orbit-entropy  ── POST /api/v1/events/batch ──►  Orbit
(:7400)                        (polls every 15 s)
```

## What it sends

| Entropy | Orbit event |
|---|---|
| a run has started | `experiment.started`, id `entropy-run-<run id>-started`, at the run's start time |
| a run has finished | `experiment.completed`, id `entropy-run-<run id>`, at the run's end time |

For a finished run:

- **outcome**: the verdict (`passed`, `failed`, `inconclusive`, `aborted`)
  and the duration. Orbit classifies `passed` as success, `failed` as failure,
  and the others as neutral.
- **subject**: the experiment (`{"type": "experiment", "id": "<name>"}`), so
  every run of one experiment is grouped as related activity.
- **summary**: experiment, version, verdict and Entropy's reason.
- **payload**: the full run from `GET /api/runs/{id}`: experiment snapshot,
  assertions, timeline.
- **links**: the run page in Entropy, as a `report` link. It appears in the
  Report Center.
- **metadata**: run id, experiment version, re-run of.

The ids come from Entropy's run ids, so the forwarder can be stopped, restarted
or re-run from the beginning at any time. Orbit stores each run once and
reports the rest as duplicates.

## Set up

1. In Orbit, register an application named **Entropy** (identifier `entropy`,
   integration type *SDK*) and copy its key.
2. Run the forwarder next to Entropy:

    ```bash
    cd integrations/entropy
    export ORBIT_URL=http://localhost:8080
    export ORBIT_KEY=orb_…

    go run . -once      # send every existing run, then exit
    go run .            # keep forwarding new runs every 15 s
    ```

| Flag | Environment | Default |
|---|---|---|
| `-entropy` | `ENTROPY_URL` | `http://127.0.0.1:7400` |
| `-orbit` | `ORBIT_URL` | `http://localhost:8080` |
| — | `ORBIT_KEY` | required |
| `-interval` | — | `15s` |
| `-once` | — | `false` |

!!! note "Port 8080"
    Some services that Entropy tests also listen on 8080. If yours does, run
    Orbit on another port (`ORBIT_PORT` in `.env`) and set `ORBIT_URL` to match.

## Use it as a template

The forwarder is about 150 lines and shows the whole pattern for connecting a
system that has an API but cannot send events itself:

1. Read the system's state.
2. Map each thing that happened to an envelope, with an **id derived from the
   system's own ids**.
3. Send in batches, and log rejected items.

Nothing in Orbit has to change to add the next application. The
[Synapse](synapse.md) forwarder follows the same pattern. For a system that
can send webhooks, see [Clockwork](clockwork.md).
