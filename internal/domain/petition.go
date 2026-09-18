package domain

import "time"

type Petition struct {
	ID   int64
	Goal *int64
	Open bool
}

type PetitionVersion struct {
	ID           int64
	PetitionID   int64
	Body         string
	CreatedAt    time.Time
	SourceLocale string
}

type SignatureStatus string

const (
	StatusPending   SignatureStatus = "pending"
	StatusConfirmed SignatureStatus = "confirmed"
)

type VerificationMethod string

const (
	MethodEmail    VerificationMethod = "email"
	MethodBypassed VerificationMethod = "bypassed"
)

type EmailKind string

const (
	EmailConfirmation  EmailKind = "confirmation"
	EmailAlreadySigned EmailKind = "already_signed"
	EmailAlreadyOnFile EmailKind = "already_on_file"
)

type ConfirmationPayload struct {
	Token           string `json:"token"`
	WithdrawalToken string `json:"withdrawal_token"`
}

type Signature struct {
	ID                 int64
	PetitionID         int64
	PetitionVersionID  int64
	Name               string
	Email              string
	Country            string
	Profession         string
	Comment            string
	PublishConsent     bool
	Published          bool
	Status             SignatureStatus
	RejectedAt         *time.Time
	VerificationMethod VerificationMethod
	CreatedAt          time.Time
}

// PublicSignature is the projection of a Signature shown on the public names list.
// It deliberately has no Email field — Email is never public (CONTEXT.md).
// See ADR-0013.
type PublicSignature struct {
	Name       string
	Country    string
	Profession string
	Comment    string
}

type Clock interface {
	Now() time.Time
}

type Mailer interface {
	SendConfirmation(address, confirmToken, withdrawalToken, locale string) error
	SendAlreadySigned(address, locale string) error
	SendAlreadyOnFile(address, locale string) error
}
