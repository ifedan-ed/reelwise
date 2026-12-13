# Reelwise for Kodi

The Kodi add-on (`service.movienight/`), served by the server as a zip at
`/kodi/`. It reports plays to Reelwise with a token; the
[devices guide](../docs/devices.md#kodi) says how to install and
connect it.

## Tests

    kodi/tests/run.sh

It runs pytest against stand-ins for Kodi's modules in a throwaway Python
image (needs Docker).

## Releasing

Raise `version` in `service.movienight/addon.xml` and add a line to
`<news>`, then rebuild the server image. Kodi doesn't update an add-on
installed from a zip: install the new zip from `/kodi/` the same way; its
settings and connection are kept.
