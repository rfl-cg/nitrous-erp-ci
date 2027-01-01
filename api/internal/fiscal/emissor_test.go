package fiscal

import (
	"fmt"
	"strings"
	"testing"
)

func TestRetornoCCCLCC(t *testing.T) {
	for _, caso := range []struct {
		cstat      int
		orientacao string
	}{
		{209, "dígito verificador"},
		{178, "credenciamento na SEFAZ"},
		{179, "regularizá-lo antes de emitir"},
		{180, "CRT da loja"},
		{181, "CNPJ do destinatário"},
		{182, "situação da IE"},
		{187, "confirme seu cadastro"},
		{170, "regularizá-lo antes de repetir o evento"},
	} {
		r := Retorno{CStat: caso.cstat, XMotivo: "Motivo oficial"}
		got := r.Mensagem()
		if !strings.Contains(got, fmt.Sprintf("SEFAZ %d", caso.cstat)) || !strings.Contains(got, caso.orientacao) || !strings.Contains(got, r.XMotivo) || r.Autorizada() || r.Denegada() {
			t.Errorf("cStat %d: %q", caso.cstat, got)
		}
	}
	r := Retorno{CStat: 778, XMotivo: "NCM inexistente"}
	if got := r.Mensagem(); got != "SEFAZ 778: NCM inexistente" {
		t.Errorf("retorno sem orientação: %q", got)
	}
}

func TestRetornoCCCLCC120AutorizaComOrientacao(t *testing.T) {
	r := Retorno{CStat: 120, XMotivo: "Autorizado com alerta", Alertas: []string{"Destinatário com restrição"}}
	for _, got := range []string{r.Mensagem(), r.MotivoAutorizada()} {
		if !r.Autorizada() || !strings.Contains(got, "cadastro do cliente") || !strings.Contains(got, r.Alertas[0]) || !strings.Contains(got, r.XMotivo) {
			t.Errorf("orientação com alerta: %q", got)
		}
		// O alerta da SEFAZ vem antes da orientação, para sobreviver ao corte do motivo.
		if strings.Index(got, r.Alertas[0]) > strings.Index(got, "cadastro do cliente") {
			t.Errorf("o alerta devia vir antes da orientação: %q", got)
		}
	}
	// Na produção, a orientação do 181/182 não fala do roteiro de homologação.
	for _, c := range []int{181, 182} {
		if got := (Retorno{CStat: c, XMotivo: "x"}).Mensagem(); strings.Contains(got, "roteiro") || strings.Contains(got, "ensaio") {
			t.Errorf("cStat %d cita a homologação: %q", c, got)
		}
	}
}
