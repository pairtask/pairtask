package protocol

// Causes of a redemption that never reached the address it was given
// (#786): fixed words in PairingJoinView.RedeemError, never an error's text.
const (
	CauseAddressNotFound   = "address_not_found"
	CauseAddressRefused    = "address_refused"
	CauseConnectionRefused = "connection_refused"
	CauseNoRoute           = "no_route"
	CauseConnectFailed     = "connect_failed"
	// CauseConnector: a sandbox's own connector didn't answer. Whether it
	// had called the address by then isn't known.
	CauseConnector = "connector_unavailable"
	// CauseTimeout is older and also ends an exchange that went quiet.
	CauseTimeout = "timeout"
)

var redeemAdvice = map[string]string{
	CauseAddressNotFound:   "no machine was found under that name; check the address for a typo",
	CauseAddressRefused:    "that address can't be used; check it for a typo, and make sure it isn't this machine's own address",
	CauseConnectionRefused: "nothing is listening at that address and port; check both, and turn on pairing on the other machine",
	CauseNoRoute:           "this machine can't reach that network; check the address and your network or VPN",
	CauseConnectFailed:     "no connection to that address; check the address and port, and that the other machine is on",
	CauseConnector:         "this sandbox's connector doesn't answer; check pairtask pairing status on the host, then try again",
	CauseTimeout:           "no answer in time; check the address and port, and that the other machine is on",
}

// RedeemAdvice says for people what to check after cause, or "" when the
// cause isn't about the address.
func RedeemAdvice(cause string) string { return redeemAdvice[cause] }
