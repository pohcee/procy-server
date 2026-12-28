# Device settings from the server

Settings of a device that are kept on the server: from device profiles and the device's own settings. The server works
out one set per device and sends it; the client applies it over its configuration file, in memory.

1. A client that takes settings sends `SettingsVersion` = 1 in its connection request. With `[client] settings_from_server
   = false` it sends -1: it refuses them. Clients before it leave it out.
2. A server that has settings sends `SettingsVersion` = 1 in `put_capabilities`, only to such a client. When a
   server doesn't, the client forgets the settings it had and runs what its file sets.
3. The server sends `put_settings` (`Put`) only to a client with `SettingsVersion` >= 1: after each connect, also when
   nothing is set, and when the set changes. It is the whole set: a field that is absent isn't set, and the client's
   file decides.
4. The client answers with `Reply`: what it couldn't use (each such setting is as its file sets it), what it runs now,
   and its network cards. A payload it can't read is an SSH error reply, and nothing changes.
5. Unknown fields are ignored. A new kind of setting raises `SettingsVersion`, and the server says which devices are too
   old for it.
