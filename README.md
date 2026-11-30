# Kut

Opinionated Go building blocks shared by InfraPI services.

Packages: [`api`](docs/packages/api.md), [`auth`](docs/packages/auth.md),
[`client`](docs/packages/client.md), [`config`](docs/packages/config.md),
[`errors`](docs/packages/errors.md), [`events`](docs/packages/events.md), [`identity`](docs/packages/identity.md), [`listener`](docs/packages/listener.md),
[`logger`](docs/packages/logger.md), [`mcp`](docs/packages/mcp.md), [`server`](docs/packages/server.md), [`std`](docs/packages/std.md),
[`tofu`](docs/packages/tofu.md), [`tracing`](docs/packages/tracing.md) and
[`vault`](docs/packages/vault.md). The [package table](docs/index.md#packages) says what
each one does and lists its import path.

## Why "Kut"

In Turkic belief, kut (Old Turkic *qut*, "blessing", "fortune") is the force
that gives a body its life and ties it to the heavens; the khagans held it as
the sign of their mandate to rule. Kut is that force for InfraPI's services:
each one gets its life from it, its settings, endpoints, contract and errors,
and, through its auth, the mandate Kayra gives each call.

## Install

```bash
go get github.com/infrapi/kut@v0.1.0
```

Requires Go 1.27.4 or later.

## In one minute

```go
package main

import (
	"log"

	"github.com/infrapi/kut/pkg/api"
	"github.com/infrapi/kut/pkg/config"
	"github.com/infrapi/kut/pkg/server"
)

// the engine's own endpoints are served under its root: /apis/widgets.infrapi.io/v1/-/
var group = api.Group{Name: "widgets.infrapi.io", Version: "v1"}

func main() {
	vars, err := config.NewConfig()
	if err != nil {
		log.Fatal(err)
	}

	cfg, err := vars.GetAppConfig()
	if err != nil {
		log.Fatal(err)
	}

	engine, err := server.NewServerGin(cfg, []string{group.Root()})
	if err != nil {
		log.Fatal(err)
	}

	if err := engine.Run(cfg.AppListenAddress); err != nil {
		log.Fatal(err)
	}
}
```

Continue with [Getting started](docs/getting-started.md), or browse the [documentation](docs/index.md).

## License

Apache 2.0, see [LICENSE](https://github.com/infrapi/kut/blob/main/LICENSE).
