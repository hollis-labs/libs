package content

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// MediaKind describes the renderer-neutral kind of a logical media object.
// Providers remain provenance and never become media kinds.
type MediaKind string

const (
	MediaImage     MediaKind = "image"
	MediaVideo     MediaKind = "video"
	MediaAudio     MediaKind = "audio"
	MediaDocument  MediaKind = "document"
	MediaTimedText MediaKind = "timed_text"
	MediaOther     MediaKind = "other"
)

// Valid reports whether k is one of the defined kinds.
func (k MediaKind) Valid() bool {
	switch k {
	case MediaImage, MediaVideo, MediaAudio, MediaDocument, MediaTimedText, MediaOther:
		return true
	default:
		return false
	}
}

// AttachmentRole is the part an attachment plays in an item.
type AttachmentRole string

const (
	AttachmentPrimary     AttachmentRole = "primary"
	AttachmentGalleryItem AttachmentRole = "gallery_item"
	AttachmentHero        AttachmentRole = "hero"
	AttachmentInline      AttachmentRole = "inline"
	AttachmentPoster      AttachmentRole = "poster"
	AttachmentTranscript  AttachmentRole = "transcript"
	AttachmentOther       AttachmentRole = "other"
)

// Valid reports whether r is one of the defined roles.
func (r AttachmentRole) Valid() bool {
	switch r {
	case AttachmentPrimary, AttachmentGalleryItem, AttachmentHero,
		AttachmentInline, AttachmentPoster, AttachmentTranscript, AttachmentOther:
		return true
	default:
		return false
	}
}

// ContentDigest is an integrity identity, currently restricted to SHA-256 by
// the v1 capture contract.
type ContentDigest struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}

var sha256Hex = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Normalized lower-cases the digest, accepts "sha-256" for "sha256", and
// fails unless it is a SHA-256 of 64 hexadecimal characters.
func (d ContentDigest) Normalized() (ContentDigest, error) {
	d.Algorithm = strings.ToLower(strings.TrimSpace(d.Algorithm))
	d.Value = strings.ToLower(strings.TrimSpace(d.Value))
	if d.Algorithm == "sha-256" {
		d.Algorithm = "sha256"
	}
	if d.Algorithm != "sha256" || !sha256Hex.MatchString(d.Value) {
		return ContentDigest{}, fmt.Errorf("digest must be sha256 with 64 lowercase hexadecimal characters")
	}
	return d, nil
}

// Empty reports whether neither field is set.
func (d ContentDigest) Empty() bool {
	return strings.TrimSpace(d.Algorithm) == "" && strings.TrimSpace(d.Value) == ""
}

// DigestBytes returns the SHA-256 ContentDigest of b.
func DigestBytes(b []byte) ContentDigest {
	sum := sha256.Sum256(b)
	return ContentDigest{Algorithm: "sha256", Value: hex.EncodeToString(sum[:])}
}

// DigestText returns the hexadecimal SHA-256 of text.
func DigestText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// StableMediaAssetID returns a position-independent identifier for a logical
// media object and the identity key it was derived from. Identity precedence
// is the provider's media ID, then a stable source locator, then the
// client/source key as a fallback; the media kind and position never take part.
func StableMediaAssetID(sourceRegistrationID, provider, providerMediaID, sourceMediaKey, sourceLocator string) (string, string) {
	preferred := strings.TrimSpace(providerMediaID)
	if preferred == "" {
		preferred = strings.TrimSpace(sourceLocator)
	}
	if preferred == "" {
		preferred = strings.TrimSpace(sourceMediaKey)
	}
	key := strings.Join([]string{
		strings.TrimSpace(sourceRegistrationID),
		strings.ToLower(strings.TrimSpace(provider)),
		preferred,
	}, "\n")
	identityKey := DigestText(key)
	return DigestText("media-asset\n" + identityKey), identityKey
}

// StableAssetVariantID returns the identifier of one representation (variant)
// of a media asset.
func StableAssetVariantID(mediaAssetID, variantIdentity string) string {
	return DigestText("asset-variant\n" + strings.TrimSpace(mediaAssetID) + "\n" + strings.TrimSpace(variantIdentity))
}
