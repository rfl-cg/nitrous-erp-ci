package exportacao

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPlanejarBrutas(t *testing.T) {
	p := PlanejarBrutas([]LinhaCatalogo{
		{"pessoas", "id", "uuid"}, {"pessoas", "tenant_id", "uuid"}, {"pessoas", "nome", "text"}, {"pessoas", "deleted_at", "timestamp with time zone"},
		{"pessoas", "busca", "tsvector"}, {"pessoas", "foto_key", "text"},
		{"users", "id", "uuid"}, {"users", "senha_hash", "text"}, {"users", "email", "text"},
		{"cartao_faturas", "cartao_id", "uuid"}, {"cartao_faturas", "cartao", "text"},
		{"webhooks", "url", "text"}, {"webhooks", "nome", "text"},
		{"refresh_tokens", "id", "uuid"}, {"refresh_tokens", "token_hash", "text"},
		{"entrada_xml_anexos", "id", "uuid"}, {"entrada_xml_anexos", "conteudo", "bytea"}, {"entrada_xml_anexos", "nome", "text"},
		{"sem_id", "foto", "bytea"}, {"sem_id", "nome", "text"},
	})
	nomes := map[string]TabelaBruta{}
	for _, tb := range p.Exportadas {
		nomes[tb.Nome] = tb
	}
	if _, ok := nomes["refresh_tokens"]; ok || p.Excluidas["refresh_tokens"] == "" {
		t.Errorf("refresh_tokens devia estar excluída com motivo: %v", p.Excluidas)
	}
	if got := strings.Join(nomes["pessoas"].cabecalho(), ","); got != "id,tenant_id,nome,deleted_at" {
		t.Errorf("pessoas: %s", got)
	}
	if !nomes["pessoas"].Apagavel || !strings.HasSuffix(nomes["pessoas"].sql(), `FROM "pessoas" WHERE deleted_at IS NULL`) {
		t.Errorf("registros apagados não podem sair: %s", nomes["pessoas"].sql())
	}
	if got := strings.Join(nomes["users"].cabecalho(), ","); got != "id,email" {
		t.Errorf("a senha não pode sair: %s", got)
	}
	if got := strings.Join(nomes["cartao_faturas"].cabecalho(), ","); got != "cartao_id" { // liberada; «cartao» fica de fora
		t.Errorf("cartao_faturas: %s", got)
	}
	if got := strings.Join(nomes["webhooks"].cabecalho(), ","); got != "nome" {
		t.Errorf("a URL do webhook não pode sair: %s", got)
	}
	if got := strings.Join(nomes["entrada_xml_anexos"].cabecalho(), ","); got != "id,conteudo,nome" || len(nomes["entrada_xml_anexos"].binarias()) != 1 {
		t.Errorf("a coluna binária sai como arquivo: %s", got)
	}
	if q := nomes["entrada_xml_anexos"].sql(); !strings.Contains(q, "'arquivos/entrada_xml_anexos/' || id::text || '.conteudo'") {
		t.Errorf("caminho do arquivo: %s", q)
	}
	if got := strings.Join(nomes["sem_id"].cabecalho(), ","); got != "nome" || len(nomes["sem_id"].Omitidas) != 1 || nomes["sem_id"].Omitidas[0].Motivo != motivoSemID {
		t.Errorf("binária sem id fica de fora com o motivo: %+v", nomes["sem_id"])
	}
	if len(nomes["pessoas"].Omitidas) != 2 {
		t.Errorf("omitidas de pessoas: %+v", nomes["pessoas"].Omitidas)
	}
	for _, o := range nomes["pessoas"].Omitidas {
		if o.Motivo == "" {
			t.Errorf("omissão sem motivo: %+v", o)
		}
	}
}

// Nenhuma coluna liberada pode ter ficado fora por engano e toda decisão traz o motivo.
func TestListasRevisadasTemMotivo(t *testing.T) {
	for tb, m := range TabelasExcluidas {
		if strings.TrimSpace(m) == "" {
			t.Errorf("tabela excluída sem motivo: %s", tb)
		}
	}
	for _, lista := range []map[string]map[string]string{ColunasLiberadas, ColunasOmitidas} {
		for tb, cols := range lista {
			for c, m := range cols {
				if strings.TrimSpace(m) == "" {
					t.Errorf("%s.%s sem motivo", tb, c)
				}
			}
		}
	}
	for tb, cols := range ColunasLiberadas {
		for c := range cols {
			if _, dupla := ColunasOmitidas[tb][c]; dupla {
				t.Errorf("%s.%s está liberada e omitida ao mesmo tempo", tb, c)
			}
		}
	}
}

var reCriar = regexp.MustCompile(`(?i)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(\w+)\s*\(`)

// Sem banco: as tabelas e colunas das listas revisadas existem nas migrations (a lista não envelhece). A conferência completa contra o
// esquema real, com todas as tabelas da empresa, é TestExportacaoEmpresaCobreTodasAsTabelas (api/internal/app).
func TestListasRevisadasExistemNasMigrations(t *testing.T) {
	arqs, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.sql"))
	if err != nil || len(arqs) == 0 {
		t.Fatalf("migrations: %v (%d)", err, len(arqs))
	}
	criadas := map[string]bool{}
	var todo strings.Builder
	for _, a := range arqs {
		b, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		s, _, _ := strings.Cut(string(b), "-- +goose Down")
		todo.WriteString(s)
		for _, m := range reCriar.FindAllStringSubmatch(s, -1) {
			criadas[m[1]] = true
		}
	}
	texto := todo.String()
	for tb := range TabelasExcluidas {
		if !criadas[tb] {
			t.Errorf("TabelasExcluidas: %q não é criada por nenhuma migration", tb)
		}
	}
	for _, lista := range []map[string]map[string]string{ColunasLiberadas, ColunasOmitidas} {
		for tb, cols := range lista {
			if !criadas[tb] {
				t.Errorf("%q não é criada por nenhuma migration", tb)
			}
			for c := range cols {
				if !regexp.MustCompile(`\b` + regexp.QuoteMeta(c) + `\b`).MatchString(texto) {
					t.Errorf("a coluna %s.%s não aparece nas migrations", tb, c)
				}
			}
		}
	}
}

func TestTipoLegivel(t *testing.T) {
	for tipo, quer := range map[string]string{"uuid": "identificador (UUID)", "character varying(20)": "texto", "numeric(14,2)": "número (ponto como separador decimal)", "jsonb": "JSON", "text[]": "lista ({a,b,c})", "citext": "citext"} {
		if got := tipoLegivel(tipo); got != quer {
			t.Errorf("%s: %q", tipo, got)
		}
	}
}
