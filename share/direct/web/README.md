# @pohcee/procy-direct

Byte streams from a web page straight to one local port of a Procy device, without a server in between.
[How to use it](../PROTOCOL.md#the-page), [what goes wrong](../PROTOCOL.md#codes) and `test()`, which finds out beforehand.

    npm ci
    npm run check
    npm run build          # dist/index.js and its types
    test/run.sh connects   # Chrome and a device behind two simulated routers; test/scenarios.mjs has the others
