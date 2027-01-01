# Changes to pion/sctp for Procy

A copy of [pion/sctp](https://github.com/pion/sctp) v1.12.4 (MIT license, see `LICENSE`), without its examples. The first
commit of this directory is the unmodified copy. `share/direct` uses it.

| Change | Test |
|---|---|
| Only one request to reset streams is on its way at a time, as RFC 6525 (5.1.1) demands; the streams closed meanwhile go in the next. Chrome answers a second one with an error, and then a closed data channel stays open in the browser for good. | `one_reset_test.go` |
| A retransmission that is lost too is detected like any other loss and sent again within about a round trip. It used to wait for the retransmission timer, a second or more in which the congestion window fell to one packet. | `lost_again_test.go` |
| After a loss the congestion window goes down to what the path carried lately, not to half, and further only when more than 2% of a round trip's packets are lost. Halving left a long line that now and then loses a packet nearly empty. In use when `CwndCAStep` is set. | `path_model_test.go` |
