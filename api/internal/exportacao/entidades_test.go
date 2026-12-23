package exportacao

import (
	"strings"
	"testing"
	"time"
)

func agoraFixo() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) }

// As colunas são uma lista explícita: nenhuma pode encostar em senha, chave, token ou certificado.
func TestEntidadesSemSegredo(t *testing.T) {
	es := entidadesDaEmpresa()
	if err := verificarSegredos(es); err != nil {
		t.Fatal(err)
	}
	vistos := map[string]bool{}
	for _, e := range es {
		if vistos[e.arquivo] {
			t.Errorf("arquivo repetido: %s", e.arquivo)
		}
		vistos[e.arquivo] = true
		for _, c := range e.colunas {
			if strings.TrimSpace(c.desc) == "" {
				t.Errorf("%s: coluna %q sem descrição", e.arquivo, c.titulo)
			}
		}
	}
}

func TestVerificarSegredosRecusa(t *testing.T) {
	for _, expr := range []string{"u.senha_hash", "p.token", "k.api_key", "f.certificado", "c.csc", "x.refresh_token", "u.totp_segredo"} {
		err := verificarSegredos([]entidade{{arquivo: "x.csv", from: "t", ordem: "1", colunas: []coluna{txt("Valor", expr, "d")}}})
		if err == nil {
			t.Errorf("%s devia ser recusado", expr)
		}
	}
	if err := verificarSegredos([]entidade{{arquivo: "x.csv", from: "t", ordem: "1", colunas: []coluna{{"Senha do cliente", "t.nome", "d"}}}}); err == nil {
		t.Error("título com «senha» devia ser recusado")
	}
}

func TestLeiameDescreveTodasAsColunas(t *testing.T) {
	a := arquivoGravado{caminho: "a.csv", desc: "x", colunas: []string{"Nome", "Vr. Varejo", "Coluna nova"}}
	txt := montarLeiame("Empresa", agoraFixo(), []arquivoGravado{a})
	if !strings.Contains(txt, "- Nome: Nome do item.") || !strings.Contains(txt, "«Varejo»") {
		t.Errorf("dicionário: %s", txt)
	}
	if !strings.Contains(txt, "(sem descrição)") {
		t.Error("coluna sem descrição devia ser marcada")
	}
}
