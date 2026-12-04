# gVisor with sandbox fork, for sand

This branch is upstream gVisor at the head of the sandbox-fork RFC pull request
([gvisor#17869](https://github.com/gvisor/gvisor/pull/17869), design in
[gvisor#17850](https://github.com/gvisor/gvisor/issues/17850)) plus a command
line for it, so that the fork can be used without linking against runsc.

The whole difference from the pull request is:

- `runsc/cmd/template.go`, registered in `runsc/cmd/BUILD` and
  `runsc/cli/maincli/maincli.go`
- `sand-build.sh` and this file

## Build

```sh
./sand-build.sh        # needs Docker; output in ./bin
```

## Commands

```sh
runsc template [-workers N] -bundle DIR ID   # boot a template; returns when it is frozen
runsc template -list                         # templates as JSON
runsc template -delete ID                    # destroy a template and its forks
runsc fork [-env K=V] [-cgroup-path PATH] [-bundle DIR] TEMPLATE ID
```

`template` and `fork` give their own stdout and stderr to the sandbox, so both
must be regular files opened with `O_APPEND`. A forked sandbox is an ordinary
container afterwards: `exec`, `pause`, `checkpoint`, `kill`, `delete`.

The template's workload freezes itself: it writes `1` to
`/proc/gvisor/checkpoint` and reads from the same descriptor. Each fork resumes
from that read, which returns `restore`.

Required flags and setup, all checked by the RFC code: `--platform=kvm` (or
`slimvm`), `--directfs=false`, `--network=none` or `sandbox`, no `--rootless`,
and an EROFS root filesystem given through the `dev.gvisor.spec.rootfs.*`
annotations. Build the image with `mkfs.erofs -Enoinline_data`: this base
predates upstream's support for mapping inline file tails.

## Keeping up with upstream

Rebase onto a newer revision of the pull request, or onto master once the
feature lands, and re-apply the one commit that adds the files above.
