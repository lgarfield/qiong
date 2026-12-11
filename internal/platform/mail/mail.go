package mail

import "errors"

var ErrPermanent = errors.New("mail delivery rejected permanently")

type LoginMessage struct {
	ID   [16]byte
	To   string
	Link string
}
