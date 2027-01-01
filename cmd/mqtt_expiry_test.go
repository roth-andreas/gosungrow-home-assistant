package cmd

import (
	"testing"

	"github.com/roth-andreas/gosungrow-home-assistant/cmdHassio"
	"github.com/spf13/cobra"
)

func TestPublishedPowerCarriesTheReadingExpiry(t *testing.T) {
	transport := &pvTestTransport{}
	c := pvCommand(t, transport)
	c.Client.ReadingExpiry = mqttReadingExpiry
	data := decodedNinePVCommandSnapshot(t, 9, false)
	if err := c.publishPlantPVPower(&data, false); err != nil {
		t.Fatal(err)
	}
	for _, publication := range transport.publications {
		if _, discovery := publication.payload["unique_id"]; discovery {
			if publication.payload["expire_after"] != float64(1800) {
				t.Fatalf("discovery = %v", publication.payload)
			}
			return
		}
	}
	t.Fatal("no discovery published")
}

func TestOnlyKnownSchedulesSetTheReadingExpiry(t *testing.T) {
	c := &CmdMqtt{Client: &cmdHassio.Mqtt{}}
	if err := c.CmdMqttSync(&cobra.Command{}, []string{"not", "a", "valid", "cron", "line"}); err == nil {
		t.Fatal("invalid schedule accepted")
	}
	if c.Client.ReadingExpiry != 0 {
		t.Fatalf("supplied schedule expires after %s", c.Client.ReadingExpiry)
	}
}
