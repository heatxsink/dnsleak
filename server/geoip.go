package server

import (
	"log"
	"net"

	"github.com/oschwald/geoip2-golang"
)

// GeoIP wraps MaxMind country and ASN database readers.
type GeoIP struct {
	country *geoip2.Reader
	asn     *geoip2.Reader
}

// NewGeoIP opens the given database files. Empty paths are skipped.
// Bad paths log a warning and continue (graceful degradation).
func NewGeoIP(countryPath, asnPath string) *GeoIP {
	g := &GeoIP{}
	if countryPath != "" {
		r, err := geoip2.Open(countryPath)
		if err != nil {
			log.Printf("warning: could not open GeoIP country database %s: %v", countryPath, err)
		} else {
			g.country = r
		}
	}
	if asnPath != "" {
		r, err := geoip2.Open(asnPath)
		if err != nil {
			log.Printf("warning: could not open GeoIP ASN database %s: %v", asnPath, err)
		} else {
			g.asn = r
		}
	}
	return g
}

// Lookup returns country code, country name, and ASN description for the given IP.
// Safe for concurrent use. Returns empty strings for missing databases or lookup failures.
func (g *GeoIP) Lookup(ip net.IP) (country, countryName, asn string) {
	if g.country != nil {
		rec, err := g.country.Country(ip)
		if err == nil {
			country = rec.Country.IsoCode
			countryName = rec.Country.Names["en"]
		}
	}
	if g.asn != nil {
		rec, err := g.asn.ASN(ip)
		if err == nil {
			asn = rec.AutonomousSystemOrganization
		}
	}
	return
}

// Close closes both database readers.
func (g *GeoIP) Close() {
	if g.country != nil {
		g.country.Close()
	}
	if g.asn != nil {
		g.asn.Close()
	}
}
