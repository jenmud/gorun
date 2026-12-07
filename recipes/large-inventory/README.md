# Large inventory (mock)

A split Gorunfile for a large fleet, shaped like an Ansible inventory: `tasks/` are roles,
`groups/` are `group_vars`, `hosts/` is the inventory. The root `Gorunfile` pulls the other
files in with [`include`](../../docs/gorunfile.md#splitting-a-large-gorunfile).

Check it without connecting to anything:

```bash
gorun list servers -f recipes/large-inventory/Gorunfile
gorun list tasks -f recipes/large-inventory/Gorunfile
```

```
large-inventory/
├── Gorunfile          # include list, globals, [servers] defaults
├── tasks/             # ≈ roles: [tasks.*] and [bundles.*]
├── groups/            # ≈ group_vars: [server_groups.*]
└── hosts/             # ≈ inventory: one line per host
```

Rules that apply (see the [full list](../../docs/gorunfile.md#splitting-a-large-gorunfile)):

- Paths in `include` are relative to the file that names them.
- A name defined in two files is an error, so file order never changes a value.
- Layering is unchanged: global, then group, then bundle, then host.

The tasks use `check` and `verify` the way Ansible modules report *ok* or *changed*:
`timezone` and `nginx-install` check first, so a rerun leaves a configured host
*unchanged*, and each change is verified. `packages` has no check, so it always runs.
`gorun check -f recipes/large-inventory/Gorunfile` shows which hosts would change.

The hosts file lists six machines as a sample. A real 69-host fleet would have the same shape.
