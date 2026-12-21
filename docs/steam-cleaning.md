# Steam cleaning

The Steam cleaning page (Steam settings → Advanced clearing) deletes selected
files and registry values from your Steam installation. Every button deletes
the related file(s) immediately, so read this first:

- Close Steam before cleaning. The page has a button to close Steam for you.
- Deleting `loginusers.vdf` makes XinSteamSwitcher show no accounts. Log in
  to them again through Steam to get them back.
- Deleting `config.vdf`, `ssfn*` files, or the `RememberPassword` /
  `AutoLoginUser` registry values signs you out of Steam; you will need your
  password (and Steam Guard) to log back in.
- Cache folders (`appcache`, `htmlcache`, `httpcache`, `depotcache`) are
  rebuilt by Steam on next launch. Clearing
  them can fix a broken Steam UI, but the first launch afterwards is slower.
- Log and dump folders (`logs`, `dumps`, `*.log`) are safe to clear and are
  often the first step when Steam misbehaves.

If you are not sure which button you need, start with the general cache and
log buttons and only use the login-history buttons when you intend to sign
out of Steam completely.
