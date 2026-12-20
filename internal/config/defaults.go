// SPDX-License-Identifier: GPL-3.0-only

// Package config holds the initial values of the specification and loads the
// user configuration.
package config

import "time"

// Initial values from docs/spec.md. They may be tuned after evaluation; when
// one changes, docs/spec.md changes in the same commit.
const (
	// §2.1 scan options.
	Concurrency   = 4
	TargetTimeout = 30 * time.Second
	// §4.4 the longest a rendered page is waited on to settle; a page
	// that keeps polling is read as it is then.
	RenderSettleMax = 10 * time.Second
	// §4.4 how deep nested frames are read for html.dom when rendering.
	RenderFrameDepth = 3
	// §4.1 the time limit of each of the ten JARM handshakes.
	JARMProbeTimeout = 5 * time.Second

	// §4.2 common limits.
	MaxConnsPerHost          = 2
	RequestsPerSecondPerHost = 2
	MaxResponseBytes         = 10 << 20
	MaxDecompressedBytes     = 10 << 20
	MaxRedirects             = 10
	MaxAssetFiles            = 20
	MaxAssetBytes            = 10 << 20
	RenderWait               = 8 * time.Second

	// §5.1 values longer than this are stored in bodies/ instead of inline.
	InlineValueMaxBytes = 4096

	// §5.2 html.dom evidence kept per CSS selector.
	MaxDOMMatches = 50

	// §5.3 a run of letters, digits, '_' or '-' at least this long that mixes
	// letters and digits is redacted as a token.
	TokenMinLength = 32
	// §5.3 shorter -H values (such as "Accept-Language: en") are not
	// secrets and would corrupt unrelated text if replaced.
	SecretMinLength = 8

	// §6.3 fallback regular expression engine.
	FallbackMatchTimeout = 50 * time.Millisecond
	FallbackMaxInput     = 1 << 20

	// §6.6 packs.
	PackStaleAfter = 30 * 24 * time.Hour

	// §7.2 confidence.
	SameSelectorDecay = 0.5
	BandConfirmed     = 0.9
	BandLikely        = 0.6
	BandPossible      = 0.3

	// §7.2 default weight per selector.
	WeightHash          = 0.9
	WeightGlobalVersion = 0.9
	WeightCNAME         = 0.9
	WeightVendorHeader  = 0.85
	WeightMeta          = 0.8
	WeightReference     = 0.7
	WeightValue         = 0.7
	WeightWeak          = 0.6
	WeightBody          = 0.4
	WeightInfra         = 0.3

	// §7.3 relations.
	RequiresMinConfidence = 0.6

	// §8.2 AI selection and budget.
	AIValueMaxChars  = 200
	AIMaxInputTokens = 8000

	// §8.4 AI confidence.
	AICertaintyHigh   = 0.6
	AICertaintyMedium = 0.45
	AICertaintyLow    = 0.3
	AIMaxConfidence   = 0.6

	// §8.6 AI provider.
	AITimeout  = 60 * time.Second
	AICacheTTL = 30 * 24 * time.Hour

	// §8.7 rule proposals.
	ProposeMinLiteral = 6

	// §9.1 evidence values in results are cut to this many characters.
	OutputValueMaxChars = 200
)
