package integracoes

import (
	"testing"
	"time"
)

// DUP-267: o certificado do banco conta como o A1 fiscal, com o relógio fixo.
func TestEstadoDoBanco(t *testing.T) {
	agora := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const vencido = "O certificado venceu: renove no portal do banco."
	sim, nao := true, false
	casos := []struct {
		nome         string
		falta        time.Duration
		testeOK      *bool
		testeErro    string
		estado, erro string
		atencao      string
	}{
		{"31 dias", 31 * 24 * time.Hour, nil, "", "conectada", "", ""},
		{"30 dias e meio", 30*24*time.Hour + 12*time.Hour, &sim, "", "conectada", "", ""},
		{"30 dias exatos", 30 * 24 * time.Hour, nil, "", "conectada", "", "Certificado vence em 30 dias"},
		{"2 dias exatos", 48 * time.Hour, nil, "", "conectada", "", "Certificado vence em 2 dias"},
		{"meio dia", 12 * time.Hour, nil, "", "conectada", "", "Certificado vence em 1 dia"},
		{"instante do vencimento", 0, nil, "", "erro", vencido, ""},
		{"venceu há meio dia", -12 * time.Hour, &nao, "senha errada", "erro", vencido, ""},
		{"teste recusado antes do aviso", 12 * time.Hour, &nao, "", "erro", "O banco recusou o último teste.", ""},
		{"teste recusado com motivo", 90 * 24 * time.Hour, &nao, "senha errada", "erro", "senha errada", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ate := agora.Add(c.falta)
			r := resumo{Validade: &ate}
			estadoDoBanco(&r, c.testeOK, c.testeErro, agora)
			if r.Estado != c.estado || r.Erro != c.erro || r.Atencao != c.atencao {
				t.Fatalf("estado=%q erro=%q atenção=%q; quer %q %q %q", r.Estado, r.Erro, r.Atencao, c.estado, c.erro, c.atencao)
			}
		})
	}
	var r resumo
	estadoDoBanco(&r, nil, "", agora)
	if r.Estado != "conectada" || r.Erro != "" || r.Atencao != "" {
		t.Fatalf("sem certificado: %+v", r)
	}
}
