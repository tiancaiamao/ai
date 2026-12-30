# Session-owned tasks and asynchronous completion

**Status:** Both runtimes persist complete tool batches before dispatch. Managed execution and completion delivery are enabled by default for persistent sessions that allow `bash` and both task controls. · **Issue:** [#558](https://github.com/tiancaiamao/ai/issues/558) · **Applies to:** TinyActor (TA) on `main`; the Go runtime was removed from `main` and lives on the [`go` branch](https://github.com/tiancaiamao/ai/tree/go) (commit `2868ba8`, blocking fixes only), local Unix execution

> **Coordinate note:** `pkg/...` paths below refer to the `go` branch; `main` contains only the TA paths (`6/modules/`, `6/src/`). TA-side behavior contracts continue in [`6/docs/`](../6/docs/design/README.md).

## Delivery phases

1. **Tool-batch durability (Go and TA).** Persist the whole batch before dispatch, repair interrupted batches without replay, and serialize recovery and compaction with active turns. No changes to `bash` deadlines or tool schemas.
2. **Managed shell execution (Go and TA).** Run `bash` once with an independent worker and durable results. Expose wait and cancel through the existing role allowlist. See the [task guide](https://github.com/tiancaiamao/ai/blob/go/pkg/tasks/README.md) (`go` branch).
3. **Completion delivery (Go and TA).** Add receipts, safe idle wakeups and ACP turn correlation; migrate bundled skills before enabling automatic handoff.

A foreground wait limit must not destroy work. A normal `bash` call runs once. If the command outlives the foreground budget, the tool returns a handle to the running command. A session can finish its current turn, perform unrelated work, or wait explicitly. Completion is delivered to that session even if no user prompt arrives.

## 1. Scope and invariants

Before managed execution, the harness tied command lifetime to a tool call. Go's `BashTool.Execute` uses a deadline, deferred cancellation and in-memory pipe readers. TA's `raw_run_timed` kills the process tree at its deadline; a `Proc` also has an actor owner. Both executors collect a batch of tool results before continuing. Replacing only the timeout message would leave the original cancellation and output ownership in place.

The observed workarounds include repeated log polling, chained sleeps and per-skill completion files. The session registry tracks shell invocations. Skills use the same wait and notification mechanisms regardless of which command they run.

1. A tool call produces exactly one tool result. A later task completion is a separate event. A timeout, reconnect or ambiguous launch never automatically re-executes the command.
2. Execution, foreground waiting and notification delivery are independent. A terminal result remains queryable after notification. A task belongs to one session, not to a prompt, transport connection or OS PID.
3. While a session is active, completion can start a model turn. While no harness is running, the shell wrapper can record a result but cannot start a model. Session activation reconciles records.
4. Ordinary shell semantics apply to one invocation. Arbitrarily detached descendants, interactive terminals, machine reboot recovery, multi-turn business completion, marker/regex subscriptions and a persistent general-purpose prompt queue are outside this contract.

## 2. Shell execution boundary

### 2.1 Argument and descriptor ownership

Run existing policy checks, workspace/environment capture and approved stdin/sudo handling **before** wrapping. Pass the entire resulting command string as one argument. The following illustrates the argument boundary, not a launcher implementation:

```text
harness → fixed outer wrapper, argv[1] = resolved_command
           └─ /bin/sh -c "$1"       # one invocation of the inner shell
                 ├─ commands, pipelines, redirects, lists, subshells
                 └─ shell exit status → wrapper → result.json
```

The inner shell alone parses the command text. The wrapper must not concatenate user text with its own script, use `eval`, split on operators, rewrite pipelines, enable `pipefail`/`errexit`, or append a status command to user input. Capturing output connects the inner shell's inherited stdout/stderr to task-owned drains **outside** the user expression. Keep control descriptors private. Preserve stdin, cwd, environment and shell positional semantics. The tool name `bash` does not imply Bash extensions: the existing interpreter is `/bin/sh`.

| Expression | Observable contract |
|---|---|
| `a \| b >out 2>&1 && c` | Inner shell creates the pipeline and file. `c` runs according to the pipeline's normal status. Redirected data is not duplicated into the task log. |
| `a; b`, `(a && b) \| c`, quoted operators, command substitution, here-documents | Same expansion, sequencing and aggregate status as direct execution of the resolved command. |
| `a & p=$!; b; wait "$p"` | The shell waits for `a` and returns the status of `wait`. This is still one task. |
| `a &` | The shell can exit before `a`. Its status does **not** prove `a` succeeded. No independent task ID or completion guarantee for `a`. Do not use bare `&` for managed background work. |
| `exit 7`, `exec program` | Only the inner shell exits or is replaced. The outer writer can still publish the status. |

The shell's exit, not stdout EOF, ends the invocation. Bound the final pipe drain when descendants retain descriptors. Do not keep a task, timer or reader alive indefinitely for such descendants. Clean up residual processes in the owned command group at closure; this can terminate unjoined `&` jobs. Deliberately detached processes outside that group are not tracked. Use an explicit owner such as tmux for interactive services. No claim of process sandboxing is made.

### 2.2 Execution owner

PID metadata alone cannot recover an exit status after the original parent dies. A permanent supervisor adds a service lifecycle and a second control surface. Use a fixed, per-invocation shell wrapper that exits after publishing the result. There is no daemon, new binary or private control protocol. The wrapper starts **before** user code, even for short calls. At yield only the waiter changes; no reparenting or relaunch occurs at 120 seconds.

The wrapper must survive loss of the tool worker, its output pipes and the VM. Separate the writer from the command group it may have to terminate. Any timer and bounded output collector must have the same independent lifetime and be reaped on completion. Never pass the harness's ACP descriptors to the command. When approved input is available, make it available only on the command's stdin via an anonymous pipe that the launcher closes after feeding it. The wrapper must not require the launcher to survive after that input is handed over. A shell status such as 137 alone is not proof of a signal, timeout or operator action.

The Go worker uses a group guardian; the TA worker can retain the shell group leader without reaping it. TA launches a private precompiled worker image with the matching `tavm`; it does not compile at command launch or expose a new CLI command. Both keep group identity until the last signal, probe only for absence after reaping, and leave the reservation active when closure cannot be confirmed. A signal probe's permission error is not confirmation. TA does not signal a group from persisted PID metadata.

**Feasibility gate:** demonstrate detached launch, cancellation, output bounds and an offline hard deadline on macOS and Linux for both runtimes before enabling automatic yield. TA's owned `Proc` alone is insufficient. Do not assume GNU `timeout` or a `setsid` executable on macOS. If an upstream process primitive is necessary, resolve that dependency first. Measure the short-command launch and IO overhead against the direct path. Do not silently ship PID-only recovery.

## 3. Tool and model contract

### 3.1 Deadlines

All durations below are seconds from launch. The foreground budget controls when `bash` returns; only the execution deadline requests termination.

| `bash` input | Foreground wait | Execution deadline |
|---|---:|---:|
| `timeout` omitted | 120 | 14,400 |
| `timeout=60` | 60 | 60 |
| `timeout=120` | 120 | 120 |
| `timeout=600` | 120 | 600 |
| `timeout=0` | 120 | None |

Preserve the distinction between omission and an explicit value across schema defaults, parsing and normalization. Retain the existing positive cap of 14,400. Reject invalid inputs before launch. A committed result wins a race with either timer; a due execution deadline takes precedence over yield. When termination is pending, report `cancelling`, never a confirmed kill. Model, client `send/watch`, tool queue and global runtime deadlines remain separate.

### 3.2 Result seen by the model

Short calls retain the existing output and exit-code rendering. A foreground execution timeout identifies the terminated task by ID; it does not recommend tmux as a retry strategy. A yield is a successful **tool handoff**, neither command success nor execution failure. The following is the required information and ordering in the tool result, independent of ACP presentation:

```text
RUNNING IN BACKGROUND — NOT KILLED. Foreground wait ended after 120s.
Task t17 is still running. Do not rerun this command. Completion will notify this session.
Need the result now: task_wait(ids=["t17"], timeout=600).
Still needed later: continue other work or end this turn. No longer needed: task_kill(id="t17").
Execution limit: 14400s from launch. Log: tasks/t17/output.log
--- untrusted output tail (partial) ---
...
```

The first lines are harness-authored, not inferred from stdout. Provide `status=running`, task ID, elapsed time, actual hard limit (or `none`), notification availability and log reference as structured fields where supported. Keep the text contract for text-only clients. Reserve space for the complete control header before truncating **only** the untrusted tail. Shorten optional details first. Never offload the only copy of the ID or action guidance. Preserve the header through Go head/tail truncation, TA prefix truncation, provider conversion, compaction and recovery. Do not render legacy `timed out`, `terminated`, tmux retry or generic failure hints for a yield.

| Observation | Meaning and required action |
|---|---|
| `running` | Do not retry. Choose wait, keep for an identified purpose, or cancel. Before abandoning a plan, inspect its outstanding tasks and stop those no longer needed. |
| `task_wait` returns `timeout` | Only this wait expired. The task was **not stopped**. Return IDs, elapsed time, bounded tail and log growth over the interval (`null` if unknown). Silence alone is not a hang. |
| `cancelling` | Termination requested but unconfirmed. Retain ownership and capacity accounting. Await confirmation; do not start a replacement. |
| `exited`, `timed_out`, `cancelled`, `start_failed` | Return the recorded status, available exit code and diagnostic tail. `timed_out` means an enforced execution deadline, not a yielded wait. Never infer business success from tool transport success. |
| `unknown` | State cannot be verified. Show reason and log reference. Do not guess, signal a stale PID or automatically rerun. |

`task_wait(ids, timeout=600)` returns all already-ready results when any requested task becomes ready. An empty string `cursor` is equivalent to omission; a nonempty string is valid only with `ids=[]` and `timeout=0`. An explicit wait observes records without selecting a delivery route; an unverified result is inspectable but does not release capacity or acknowledge a completion. `timeout=0` is a snapshot, not an infinite wait. Cancelling a wait releases only the waiter. `task_kill(id)` is idempotent and session-scoped; return the existing terminal result or the confirmed/requested cancellation state. Reject out-of-scope IDs without revealing another session's tasks. Cancellation applies only to the owned command group, not to external work observed by a client.

### 3.3 Resource ownership and enforcement

- Before every model request, include a bounded, session-derived summary of outstanding IDs, age and deadlines when relevant to new work, recovery or a change of plan. This is context, not a new user instruction or a reason to spin the model. Preserve access to all IDs through a paged snapshot using `task_wait(ids=[], timeout=0, cursor=...)`; reject empty IDs for blocking waits. Limit each page to 20 entries. No new listing tool is required.
- Reserve capacity before launch, independent of the tool executor semaphore. Limit to 10 active managed shell invocations per session, including foreground and cancelling work. Persist reservations through restart. Return an actionable capacity error with existing IDs instead of starting an untracked command. Never evict a live task to free a slot.
- The finite default applies even while the harness is offline. An explicit `timeout=0` is unbounded and must be labelled as such. Prompts must discourage it for routine work. Do not cancel useful tasks merely because a turn ends. Foreground user abort targets the foreground command; after handoff only task-specific cancellation or execution limits stop it. Explicit agent stop suppresses new wake turns until reactivation and reports surviving tasks.
- Validate owner identity and the command group before signalling. Request graceful stop, escalate after a bounded grace period and confirm closure before releasing the slot. Reap children and close timers, readers and watchers on every exit path. A failed probe is not proof of death. Reconcile uncertain reservations against verified ownership before reuse.
- Retain at most 16 MiB of task output per invocation, including rotation, with a bounded tail. Continue draining after truncation. Limit retained logs to 256 MiB per session; reserve space for active tasks, reclaim oldest completed logs first and mark missing logs explicitly. If capacity or private storage cannot be reserved, fail before side effects. Preserve unacknowledged results independently of logs. Remove acknowledged short-call artifacts; retain compact background records until session deletion. Never delete active task storage as part of transcript compaction.

## 4. Storage and recovery

`tasks/` is a proposed sibling of `messages.jsonl` under the session directory. Existing sessions need no migration. The transcript retains ordinary messages and tool results, not lifecycle entries. One-shot completion requires no parallel event journal.

| Proposed file under `tasks/<id>/` | Writer and contents |
|---|---|
| `meta.json` | Registry: version, session, originating turn/call, reservation, launch time, deadline and handoff state. |
| `launch` | One-use launch permit. The wrapper and recovery compete to atomically claim or revoke it before user code can run. |
| `owner.json` | Wrapper: verified process identity including start identity and command group. |
| `output.log` | Task-owned bounded collector. |
| `result.json` | Wrapper: immutable terminal fact, finish time, exit code when known and confirmed reason. |
| `route.json` | Registry: immutable `foreground` or `handed_off` delivery decision. |
| `cancel` | Registry: empty, idempotent cancellation request, not a terminal fact. |
| `receipt.json` | Session consumer: stable event ID and durable context reference. |

Use private directories, exclusive task IDs, one writer per record and same-directory temporary files followed by atomic rename. Do not copy secrets, raw environment, sudo input or rewritten commands to metadata. Logs are private, untrusted data. Atomic visibility is not a guarantee against device failure. Check and surface persistence failures. The TA cancellation transaction takes `route.lock`, rereads the terminal record, and writes `cancel` only if no terminal result or revoked permit is present. A repeated request is not evidence of termination. An unknown result may still accept a request but does not authorize signalling or releasing capacity.

1. **Commit the batch before dispatch.** Await durable append of the assistant message with the ordered call IDs for the entire parallel batch. If persistence fails, dispatch nothing. Use the existing compatible transcript record, not a second copy of arguments in task metadata. Each worker must receive its original call ID before execution. On recovery retain committed results, then fill missing slots once in original order. An unstarted call gets an interrupted-before-start result; an operation with no evidence of whether it ran gets an interrupted/unknown result. Do not repeat any call to repair pairing.
2. **Gate launch.** Reserve capacity, persist intent and create a unique, non-reusable launch permit before spawning. The launcher holds the registry lock until the worker claims the permit or startup fails. On launch error or a bounded startup timeout, attempt to revoke the permit; if claiming won instead, retain the ID and do not retry. The wrapper publishes its identity, then atomically renames `launch` to `claimed` before running user code. Recovery can instead rename the same source to `revoked`. Only one rename can win. A late wrapper that loses must exit without dispatch. Under exclusive registry ownership, a reservation never issued a permit, or one successfully revoked, can be released as not started. Never recreate a permit. A claimed permit requires live-owner reconciliation; a missing result is not evidence that no effects occurred.
3. **Select one result route.** Serialize completion, yield and abort. Persist `foreground` or `handed_off` before exposing the corresponding tool result. A foreground terminal fact completes only its original call, never the async inbox. Only `handed_off` shell tasks can produce completion notifications, and only after the original batch is durably paired. If a crash leaves the decision unset, reconcile once: pair a known terminal result as foreground, promote a verified running command to `handed_off`, otherwise pair an explicit unknown state and retain it for inspection. If handoff already committed, repair any missing handoff result by ID before releasing pending events.
4. On startup/current session, `--session`, ACP `session/load` and `/resume`, hydrate context, bind the new sink, subscribe, then rescan. Do not run work during historical replay. Recheck after reconnect, missed notifications and at a bounded reconciliation interval without model calls. Detach old watchers on session switches. `/new`, forks and transcript rewind do not transfer or reverse process ownership.
5. Prefer a valid terminal result. TA only reports a live wrapper for a claimed permit when the nonblocking `owner.lock` probe explicitly reports contention. An unused permit is pending, not running; probe I/O failures are surfaced, not treated as liveness. A verified live wrapper without a result is running. Missing or contradictory evidence is `unknown`, revisable if evidence arrives later. Report outstanding and undelivered outcomes in one recovery summary. Acknowledged outcomes stay queryable without waking the agent again.

## 5. Dispatch and delivery

```text
wrapper commits result for a handed-off shell → registry marks ready(session, task, terminal)
  → matching waiter, otherwise session inbox
  → next safe model boundary OR one internal turn when idle
  → receipt after durable context and successful model response
```

The identity `(session_id, task_id, terminal)` is stable across restarts. Notifications are hints, not the result store. Admit one active consumer per session; other clients observe. Serialize prompt admission, receipt claims, transition to idle and wake decisions. A check of an asynchronously updated streaming flag followed by `FollowUp` is not sufficient.

- A matching waiter claims delivery before an unsolicited notification. Other readers can query the same result. Release a claim on interruption. Do not create a second wake after normal delivery.
- During streaming or parallel tool execution, defer injection until the complete tool batch is recorded and the next model request can safely include it. Never call the interrupting `Steer` path. Coalesce ready IDs, prefer pending user input and exclude concurrent idle compaction. If a turn ends first, atomically recheck the inbox before sleeping.
- At idle, start one internal turn for the batch. In Go use a serialized entry point shared with prompt admission. In TA route via the current session's outer actor, not a stale worker PID. Keep exactly one external completion for each outer turn, not each tool step.
- Confirm only after the event-bearing input is durable **and** the model has responded successfully. TinyActor binds task IDs to the event or wait result in WAL `message.metadata.taskCompletionIds`; this additive metadata is not model content. Go needs a writer acknowledgement, not queue admission. On model failure retry on the next valid request, reusing the event ID. TinyActor excludes persisted event inputs from automatic model history and rebuilds the current input from unacknowledged records, including after compaction. Do not immediately self-retry a failed turn. A crash before receipt can repeat a notification; never repeat command execution to deliver it.

## 6. ACP turn isolation and skill boundaries

TinyActor's stdio and Unix socket ACP servers allocate the user turn ID in the same state transition that records the pending response. A queued prompt retains its event sink and connection owner. A peer may steer or use `/abort`; ACP `session/cancel` remains owner-scoped. The bridge exits after forwarding its terminal event. The shared outer actor delivers completions with the session ID captured at wake admission.

An autonomous wake must not settle an unrelated prompt, clear its pending slot or accept its cancellation. Use additive, negotiated `turn_id` and origin (`user` or `task_wake`) metadata on existing ACP messages. Correlate responses by connection and request, and observed completions by turn ID. Keep an unbound watch observational. Do not expose an autonomous `_turn_end` as the answer to a legacy waiter. Apply the same isolation to stdio and Unix sockets. Synchronous slash responses do not fabricate turns.

The runtime manages the shell invocation without interpreting its command text. Skills retain responsibility for starting external work, interpreting client outcomes, reconnecting and cleaning up resources they own. No new CLI flag, cross-session registration or parent-child mapping is required.

For example, a skill can continue to run `ai watch --id CHILD_RUN --follow --pretty`. If `bash` yields, the task ID refers to the local watch client. The agent may wait for that ID or end its turn and receive a completion notification. A client timeout or disconnect does not establish that the observed work failed. Cancelling the watch stops the client, not the observed service. Recovery restores the client's recorded outcome, not the state of the external work.

## 7. Migration requirements

Enable yield only when the following surfaces agree. Paths below identify existing integration points, not independent implementations of task policy.

| Surface | Required change |
|---|---|
| Execution | In `pkg/tools/bash.go` separate the default foreground budget from `SetTimeout`, command cancellation and legacy kill hints. In `6/modules/tools/exec.ta` and `6/src/deps.ta` separate omitted values from `ExecCtx` defaults and apply yield only to bash. Preserve actual cwd/env and stdin. Do not change `6/modules/tools/fs.ta` grep or every timed `ProcCall`. |
| Registration and permissions | Wire narrow task interfaces through `pkg/app/rpc_setup.go`, `pkg/tools/registry.go`, `pkg/context/conversion.go`, `pkg/context/token_estimation.go`, `pkg/app/rpc_handlers.go`, TA `config.ta`, `tools/registry.ta`, `exec.ta` and `src/deps.ta` under `6/`. Validate filtered schemas and execution permissions together. Add both controls to bash-enabled bundled roles (`roles/{example,orchestrator,validator}/agent.yaml`). If an external allowlist excludes controls, do not silently widen access or create uncontrollable tasks: retain explicitly advertised foreground-only hard deadlines for that role. |
| Input repair and tool loops | Audit `pkg/agent/tool_call_normalize.go`, `tool_tag_parser.go` and `tool_exec.go` for aliases, fallback lists, inferred commands and malformed input examples. Preserve explicit timeouts on every accepted path or reject ambiguous repair. Update Go and TA `tool_guard` rules so genuine blocking waits are not mistaken for repeated static output; retain polling protection for zero-duration snapshots. |
| Tool results and guards | Preserve the control header in `pkg/agent/tool_output.go`, `pkg/truncate/truncate.go` and TA `exec.ta`. Keep existing safety checks; update sleep, pipe-loss, partial-output and tmux misuse hints that imply kill/retry. Review `pkg/middlewares/destructive_guard.go` after truncation and TA inline `with_guard` before truncation. Do not execute or apply command rewrites to `task_wait` log text. Keep task controls in ACP kind `other` unless a shared kind is negotiated. |
| Prompt sources | Update `pkg/prompt/prompt.md` (embedded by `builder.go`), `6/modules/config.ta` `EMBEDDED_PROMPT`, `agent/system_prompt.md`, `roles/{example,orchestrator}/system_prompt.md` and tool descriptions. Cover CLI/role overrides in `pkg/app/rpc_helpers.go`. Remove conflicting default-kill, unconditional tmux and sleep-poll advice. Respect frozen session prefixes: the live tool result must be self-sufficient even under an old prompt. |
| Bundled skills | Update `skills/tmux/SKILL.md` and `skills/subagent/SKILL.md` plus its `references/troubleshooting.md`. Keep `skills/tmux/bin/tmux_wait.sh` for explicitly owned legacy tmux jobs only. Audit `skills/{review,explore,debate,code-rag}/SKILL.md` and `skills/pge/references/end-to-end-example.md`. Preserve explicit cleanup of named tmux/serve resources. Keep existing launch and cleanup workflows. On yield, wait for the existing `ai send --wait` or `ai watch` client or let completion wake the agent. Never resend a prompt because the shell yielded. Update installed copies separately; never edit user-owned skills automatically. |
| Scheduling and storage | Integrate Go `pkg/agent/{agent,loop,loop_state,executor}.go`, `pkg/app/{rpc_app,rpc_setup,rpc_session_handlers,session_compactor}.go` and TA `6/modules/{agent/loop,agent/types,session/actor}.ta`, `6/src/deps.ta`. Keep tools independent of ACP, session writers and CLI. Share record formats and fixtures, not runtime handles. |
| Transport and CLI | Update `pkg/protocol/acp.go`, `pkg/transport/hub.go`, `subcommand/{send/send,run/watch_model}.go`, `6/modules/acp/{protocol,server,client}.ta`, `6/modules/ctl/{send,flags}.ta` and `6/src/main.ta`. Preserve client wait deadlines (watch 10m, send 4m) and wait-timeout exit 2. `task_kill` is not `ai kill`. |
| Documentation | On implementation synchronize `README.md`, `CHANGELOG.md`, `pkg/{config,tools,agent}/README.md`, `docs/{ai-agent-control,test-strategy}.md`, both documentation indexes and shared ACP/session/prompt/compaction contracts. Update `docs/architecture.md` for package changes. In TA update `6/docs/upstream/DECISIONS.md`, `6/docs/modules/{03-tools,06-agent,07-ctl-subagent}.md`, relevant design notes and `6/tests/ORIGIN.md` with provenance and deviations. No changes to archives or immutable ADRs. |

## 8. Acceptance criteria

The following are release conditions for both implementations, not claims about the current runtime.

| Area | Observable behavior |
|---|---|
| Shell compatibility | Compare direct and wrapped execution for every expression in §2.1, quoting, cwd, environment, stdin, sudo handling and missing executables. A long pipeline writes its unique side effect once. An unjoined child cannot hold the collector open indefinitely. |
| Yield and model actions | Omitted, explicit 60/120/600, zero and capped timeouts follow §3. Test a silent command, a huge single line and multibyte output. The final model request still contains the ID, `NOT KILLED`, no-rerun rule, wait/keep/kill choices and deadline. A true hard timeout never claims the task is running in the background. |
| Wait, cancellation and limits | Wait for A/B, receive B first, query it again without a second wake, cancel waiting without killing A, then kill A twice safely. Saturate the active limit; verify refusal before launch, offline expiry, bounded storage and slot recovery. Confirm no leaked workers, descriptors, timers or owned process groups. |
| Scheduling | Complete tasks while streaming, while collecting parallel tools, during compaction, at the idle transition and concurrently with user input. No lost wake, concurrent model loops, interruption or duplicate tool result. Explicit stop does not immediately restart the agent. |
| Recovery | Crash after persisting a multi-call batch but before dispatching all workers; recover one paired result per ID without replay. Revoke ten unused launch permits and verify all slots return and late wrappers cannot execute. Race yield against exit and verify a foreground result never wakes the model. Stop the harness before yield, after yield and between result publication and receipt. Exercise every load path, cross-load Go and TA, and observe running, exit 0, nonzero and unknown without re-execution. Simulate stale PID, storage failure and failed model response. No stale session receives a notification. |
| ACP and skills | Two prompts on one run and an autonomous wake cannot resolve each other's waiters, including for legacy clients. A yielded watch client can time out or be cancelled while the observed service continues. The skill handles the client outcome without resending work. |
| Migration | Exercise bundled and custom allowlists, role overrides, old frozen prompts, schema order, token estimates, normalized tool calls and loop guards. Verify no active prompt, guard or bundled skill instructs the model to relaunch a yielded command. |

Extend Go `pkg/tools/bash_{timeout,background,sleep,sleeploop,find_search}_test.go`, `sudo_test.go`, `pkg/agent/tool_{call_normalize,tag_parser,exec,output,guard_pattern}_test.go` and send/watch suites. Cover TA `6/tests/{tools,deps,agent,system_prompt}_test.ta` and the `tools`, `deps`, `agent`, `scenarios`, `ctl`, `acp` vectors. Refresh both embedded prompt occurrences in `6/tests/vectors/llm/request/thinking-system.json`. Keep timed primitive tests separate from yielded bash assertions. Use offline fake models and isolated sessions.