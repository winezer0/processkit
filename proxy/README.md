# proxy

`proxy` defines proxy modes, URL protocol constants, URL/share-link normalization, validation, and child-process environment mapping shared by processkit consumers.

## Modes

| Mode | Meaning |
| --- | --- |
| `inherit` | Use the caller's configured default. Resolve this before starting a process. |
| `system` | Preserve the process proxy environment (`HTTP_PROXY`, `HTTPS_PROXY`, and related variables). |
| `custom` | Set proxy environment variables to `Policy.URL`. |
| `direct` | Clear proxy URL environment variables for the child process. |

`ModeInherit` is a policy input, not an effective process route. `ApplyEnvironment` rejects it so applications cannot accidentally start a child with an unresolved route.

## Proxy URLs

`NormalizeURL` accepts absolute `http`, `https`, and `socks5` URLs up to 4,096 bytes. It also converts `socks://` aliases and HTTP/HTTPS/SOCKS5 share links with Base64-encoded `username:password` userinfo and optional label fragments. It returns a canonical proxy URL and never includes credentials in validation errors. `ValidateURL` checks the same inputs without returning the normalized value. `socks5h://` URLs and share links are rejected; configure `socks5://` instead.

`Normalize` canonicalizes `Policy.URL` for `ModeCustom`; `Resolve` canonicalizes the global URL before resolving an inherited policy. Call `NormalizeURL` at configuration boundaries when storing or passing a raw URL outside a `Policy`.

```go
policy, err := proxy.Normalize(proxy.Policy{Mode: proxy.ModeCustom, URL: "http://127.0.0.1:8080"})
if err != nil {
    return err
}
environment, err := proxy.ApplyEnvironment(engineEnvironment, policy)
if err != nil {
    return err
}
```

`ApplyEnvironment` returns a copy of the supplied environment map. For `ModeSystem`, proxy overrides are removed so the child inherits the parent process values. `processrunner` merges the current process environment into each command automatically, so its proxy variables reach the child. For `ModeDirect`, proxy URL variables are set to empty values. `NO_PROXY` is retained for custom and direct routes and inherited from the process for system routes.
