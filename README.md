# buhin

buhin identifies the technologies a website uses, from external access alone.

- It examines one site in depth and reports every detection with its evidence.
- Judgment is deterministic rule matching. Generative AI is used only with `--ai`, and only for
  evidence the rules could not explain.
- A single binary written in Go.

> buhin is under development and has no release yet. The specification is `docs/spec.md`.

## Build

```sh
go build ./cmd/buhin
./buhin version
```

## License

GPL-3.0-only. See `LICENSE` and `NOTICE`.
