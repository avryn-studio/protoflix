package megadebrid

import (
	"context"
	"net/http"
	"testing"

	"protoflix/server/internal/debrid"
)

// The page's shape, as Mega-Debrid gave it on 2026-12-12 (cut down).
const quotaPage = `<html><table class="x"><thead><tr><th>Hoster</th><th>Free</th><th>Premium</th></tr></thead><tbody>
<tr><td class="align-left"><img src="https://cdn.mega-debrid.eu/images/hosts/unfichier.png" alt="1Fichier" /> 1Fichier</td>
	<td><i class="fa fa-remove"></i></td><td>  Unlimited <br/> </td></tr>
<tr><td><img src="https://cdn.mega-debrid.eu/images/hosts/turbobit.png" alt="Turbobit" /> Turbobit</td>
	<td>5GB/day</td><td>80GB/day <br/></td></tr>
<tr><td><img src="https://cdn.mega-debrid.eu/images/hosts/odd.png" /> Odd</td><td></td><td>ask us</td></tr>
<tr><td><img src="https://cdn.mega-debrid.eu/images/hosts/short.png" /> Short</td><td></td></tr>
</tbody></table>
<table><tr><th>Anything</th><th>Else</th></tr><tr><td><img src="/hosts/trap.png"></td><td>1GB/day</td></tr></table></html>`

func TestQuotasOfThePage(t *testing.T) {
	q := readQuotas(quotaPage)
	if len(q) != 2 || !q["unfichier"].Unlimited || q["turbobit"].Unlimited || q["turbobit"].BytesPerDay != 80e9 {
		t.Fatalf("%+v", q)
	}
	fr := readQuotas(`<table><tr><th>Hébergeur</th><th>Compte gratuit</th><th>Compte VIP</th></tr>
		<tr><td><img src='/hosts/ddl.png'></td><td></td><td>10Go/jour</td></tr><tr><td><img src='/hosts/vev.png'></td><td></td><td>Illimité</td></tr></table>`)
	if len(fr) != 2 || fr["ddl"].BytesPerDay != 10e9 || !fr["vev"].Unlimited {
		t.Fatalf("%+v", fr)
	}
	for _, bad := range []string{"", "<html>maintenance</html>", "<table><tr><td>x</td></tr></table>"} {
		if q := readQuotas(bad); len(q) != 0 {
			t.Errorf("%q: %+v", bad, q)
		}
	}
}

func TestHostersCarryTheirQuota(t *testing.T) {
	status := http.StatusOK
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php" {
			if r.URL.Query().Get("page") != "hosters" {
				t.Errorf("asked %s", r.URL)
			}
			w.WriteHeader(status)
			w.Write([]byte(quotaPage))
			return
		}
		w.Write([]byte(`{"response_code":"ok","hosters":[{"name":"turbobit","url":"Turbobit","domains":["turbobit.net"],"status":"up","type":"hoster"},
			{"name":"unknown","domains":["u.example"],"status":"up","type":"hoster"}]}`))
	})
	hs, err := c.Hosters(context.Background())
	if err != nil || len(hs) != 2 || hs[0].Quota == nil || hs[0].Quota.BytesPerDay != 80e9 || hs[1].Quota != nil {
		t.Fatalf("%+v %v", hs, err)
	}
	// Without the page, the list still comes, and no quota is made up.
	status = http.StatusServiceUnavailable
	if hs, err = c.Hosters(context.Background()); err != nil || len(hs) != 2 || hs[0].Quota != nil {
		t.Fatalf("%+v %v", hs, err)
	}
}

// "No server" is about the host; a file gone from it is about the link.
func TestHostBusyIsNotADeadLink(t *testing.T) {
	for text, want := range map[string]bool{
		"Aucun serveur disponible pour cet hébergeur.": true,
		"No server available for this hoster.":         true,
		"Fichier supprimé chez l'hébergeur":            false,
		"Lien invalide":                                false,
	} {
		if got := debrid.HostBusy(refusal(answer{Code: "ERR", Text: text})); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	// As the module 1.2.0 says it, without a reason (the Pixel, 2026-12-12).
	if !debrid.HostBusy(&debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid : Aucun serveur disponible pour cet hébergeur."}) {
		t.Error("the words of an older module are not understood")
	}
}
