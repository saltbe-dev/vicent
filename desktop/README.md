# Vicent desktop

The same UI `vicent up` serves, in its own window. It starts vicent-core when it is not
running (quitting the window leaves it running) and signs in through the core's owner-only
socket.

```sh
cd desktop && pnpm install && pnpm start   # VICENT_BIN=/path/to/vicent if it is not on PATH
node --test                                 # helpers
```

Packaging (installers, updates, the core inside the app) comes later.
