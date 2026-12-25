package ossl

import "sync/atomic"

// Properties are a process's default properties, those of the one library context its threads
// share: whether they ask for fips=yes.
type Properties struct{ fips atomic.Bool }

// FIPS is EVP_default_properties_is_fips_enabled.
func (p *Properties) FIPS() bool { return p != nil && p.fips.Load() }

// SetFIPS is EVP_default_properties_enable_fips.
func (p *Properties) SetFIPS(on bool) { p.fips.Store(on) }

// PropertiesKey is what a process's Properties are kept under, among what node keeps per process.
type PropertiesKey struct{}

// NewProperties are the default properties a process starts with, as an any.
func NewProperties() any { return new(Properties) }

// Providers are what answers a fetch: the default provider, and the legacy one when Legacy (node's
// --openssl-legacy-provider), under the default properties Props. Under fips=yes none of their
// algorithms matches: node's OpenSSL has no FIPS provider, and the base provider, whose encoders
// and decoders are fips=yes, has none of the algorithms fetched.
type Providers struct {
	Legacy bool
	Props  *Properties
}

// Fetch is whether a fetch finds an implementation of an algorithm, legacy for one only the
// legacy provider has.
func (p Providers) Fetch(legacy bool) bool { return !p.Props.FIPS() && (p.Legacy || !legacy) }
