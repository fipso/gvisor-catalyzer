// Copyright 2026 The gVisor Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/google/subcommands"
	specs "github.com/opencontainers/runtime-spec/specs-go"
	"gvisor.dev/gvisor/runsc/boot/sentryapi"
	"gvisor.dev/gvisor/runsc/cmd/util"
	"gvisor.dev/gvisor/runsc/config"
	"gvisor.dev/gvisor/runsc/container"
	"gvisor.dev/gvisor/runsc/flag"
	"gvisor.dev/gvisor/runsc/specutils"
)

// This file exposes the experimental sandbox fork API (container.CreateTemplate
// and Template.Fork) as two commands, so that it can be driven without linking
// against runsc. Both commands hand their own stdout and stderr to the sandbox
// they create; these must be regular files opened with O_APPEND.

// Template implements subcommands.Command for the "template" command.
type Template struct {
	bundleDir string
	pidFile   string
	workers   int
	list      bool
	remove    bool
	spec      *specs.Spec
}

// Name implements subcommands.Command.Name.
func (*Template) Name() string {
	return "template"
}

// Synopsis implements subcommands.Command.Synopsis.
func (*Template) Synopsis() string {
	return "boot a sandbox template that fork can clone (experimental)"
}

// Usage implements subcommands.Command.Usage.
func (*Template) Usage() string {
	return `template [flags] <template id> - boot a sandbox and freeze it as a template.
       template -list - print the templates as JSON.
       template -delete <template id> - destroy a template and the sandboxes forked from it.

The workload initializes, then writes "1" to /proc/gvisor/checkpoint and reads
from the same descriptor. The command returns once that happens. Each sandbox
made with "fork" resumes from that read, which returns "restore\n".
`
}

// SetFlags implements subcommands.Command.SetFlags.
func (t *Template) SetFlags(f *flag.FlagSet) {
	f.StringVar(&t.bundleDir, "bundle", "", "path to the root of the bundle directory, defaults to the current directory")
	f.StringVar(&t.pidFile, "pid-file", "", "filename that the template sandbox pid will be written to")
	f.IntVar(&t.workers, "workers", 1, "number of processes that serve fork requests")
	f.BoolVar(&t.list, "list", false, "print the templates as JSON instead of creating one")
	f.BoolVar(&t.remove, "delete", false, "destroy the template instead of creating it")
}

// FetchSpec implements util.SubCommand.FetchSpec.
func (t *Template) FetchSpec(conf *config.Config, f *flag.FlagSet) (string, *specs.Spec, error) {
	if t.list || t.remove {
		return "", nil, nil
	}
	if f.NArg() != 1 {
		f.Usage()
		return "", nil, fmt.Errorf("a template id is required")
	}
	if t.spec == nil {
		if t.bundleDir == "" {
			t.bundleDir = getwdOrDie()
		}
		spec, err := specutils.ReadSpec(t.bundleDir, specutils.SpecOpts{Conf: conf})
		if err != nil {
			return "", nil, fmt.Errorf("reading spec: %w", err)
		}
		t.spec = spec
	}
	return f.Arg(0), t.spec, nil
}

// Execute implements subcommands.Command.Execute.
func (t *Template) Execute(_ context.Context, f *flag.FlagSet, args ...any) subcommands.ExitStatus {
	conf := args[0].(*config.Config)
	if t.list {
		templates, err := container.ListTemplates(conf.RootDir)
		if err != nil {
			return util.Errorf("listing templates: %v", err)
		}
		type entry struct {
			ID    string `json:"id"`
			PID   int    `json:"pid"`
			Ready bool   `json:"ready"`
		}
		out := []entry{}
		for _, tmpl := range templates {
			out = append(out, entry{ID: tmpl.ID, PID: tmpl.PID, Ready: tmpl.Ready})
		}
		if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
			return util.Errorf("writing template list: %v", err)
		}
		return subcommands.ExitSuccess
	}
	if t.remove {
		if f.NArg() != 1 {
			f.Usage()
			return subcommands.ExitUsageError
		}
		tmpl, err := container.LoadTemplate(conf.RootDir, f.Arg(0))
		if err != nil {
			return util.Errorf("loading template: %v", err)
		}
		if err := container.DeleteTemplate(tmpl); err != nil {
			return util.Errorf("deleting template: %v", err)
		}
		return subcommands.ExitSuccess
	}
	id, spec, err := t.FetchSpec(conf, f)
	if err != nil {
		return util.Errorf("FetchSpec: %v", err)
	}
	if _, err := container.CreateTemplate(conf, container.TemplateArgs{
		ID:        id,
		Spec:      spec,
		BundleDir: t.bundleDir,
		PIDFile:   t.pidFile,
		Workers:   t.workers,
	}); err != nil {
		return util.Errorf("creating template: %v", err)
	}
	return subcommands.ExitSuccess
}

// stringList is a repeatable string flag.
type stringList []string

// String implements flag.Value.String.
func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

// Get implements flag.Value.Get.
func (s *stringList) Get() any {
	return []string(*s)
}

// Set implements flag.Value.Set.
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// Fork implements subcommands.Command for the "fork" command.
type Fork struct {
	bundleDir  string
	pidFile    string
	cgroupPath string
	env        stringList
}

// Name implements subcommands.Command.Name.
func (*Fork) Name() string {
	return "fork"
}

// Synopsis implements subcommands.Command.Synopsis.
func (*Fork) Synopsis() string {
	return "create a running sandbox by forking a template (experimental)"
}

// Usage implements subcommands.Command.Usage.
func (*Fork) Usage() string {
	return `fork [flags] <template id> <container id> - fork a sandbox from a template.

The new sandbox shares the template's memory copy-on-write and is managed like
any other container: exec, kill, delete. It has no network links.
`
}

// SetFlags implements subcommands.Command.SetFlags.
func (c *Fork) SetFlags(f *flag.FlagSet) {
	f.StringVar(&c.bundleDir, "bundle", "", "bundle directory recorded in the container state")
	f.StringVar(&c.pidFile, "pid-file", "", "filename that the forked sandbox pid will be written to")
	f.StringVar(&c.cgroupPath, "cgroup-path", "", "existing cgroupfs path to move the forked sandbox into, defaults to the template's cgroup")
	f.Var(&c.env, "env", "NAME=VALUE entry served to the workload through /proc/gvisor/spec_environ, replacing the template's (can be repeated)")
}

// FetchSpec implements util.SubCommand.FetchSpec.
func (*Fork) FetchSpec(*config.Config, *flag.FlagSet) (string, *specs.Spec, error) {
	return "", nil, nil
}

// Execute implements subcommands.Command.Execute.
func (c *Fork) Execute(_ context.Context, f *flag.FlagSet, args ...any) subcommands.ExitStatus {
	if f.NArg() != 2 {
		f.Usage()
		return subcommands.ExitUsageError
	}
	conf := args[0].(*config.Config)
	tmpl, err := container.LoadTemplate(conf.RootDir, f.Arg(0))
	if err != nil {
		return util.Errorf("loading template: %v", err)
	}
	forkArgs := container.ForkArgs{
		ID:          f.Arg(1),
		BundleDir:   c.bundleDir,
		PIDFile:     c.pidFile,
		CgroupPath:  c.cgroupPath,
		NetworkArgs: &sentryapi.CreateLinksAndRoutesArgs{},
	}
	if len(c.env) > 0 {
		forkArgs.Env = c.env
	}
	if _, err := tmpl.Fork(conf, forkArgs); err != nil {
		return util.Errorf("forking template: %v", err)
	}
	return subcommands.ExitSuccess
}
