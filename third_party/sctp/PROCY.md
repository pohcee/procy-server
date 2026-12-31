# Changes to pion/sctp for Procy

A copy of [pion/sctp](https://github.com/pion/sctp) v1.12.4 (MIT license, see `LICENSE`), without its examples. The first
commit of this directory is the unmodified copy. `share/direct` uses it.

| Change | Test |
|---|---|
| Only one request to reset streams is on its way at a time, as RFC 6525 (5.1.1) demands; the streams closed meanwhile go in the next. Chrome answers a second one with an error, and then a closed data channel stays open in the browser for good. | `one_reset_test.go` |
