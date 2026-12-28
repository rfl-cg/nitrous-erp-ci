package app_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/segredo"
)

// SEG-16: rotação da chave do cofre. A chave de desenvolvimento do harness (id 1) é a «antiga»; a «nova» entra como id 2.

const jwtTesteSeg16 = "segredo-de-teste-com-tamanho-suficiente" // o mesmo do setupPool: dele sai a chave de desenvolvimento do cofre

func chaveDevSeg16() []byte {
	h := sha256.Sum256([]byte("nitrous-fiscal-dev:" + jwtTesteSeg16))
	return h[:]
}

func anelSeg16(t *testing.T) *segredo.Cofre {
	t.Helper()
	nova := make([]byte, 32)
	if _, err := rand.Read(nova); err != nil {
		t.Fatal(err)
	}
	c, err := segredo.DaConfiguracaoAnel(segredo.Chaves{Atual: base64.StdEncoding.EncodeToString(nova), AtualID: 2,
		Anteriores: "1=" + base64.StdEncoding.EncodeToString(chaveDevSeg16())}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// colunasByteaSemSegredo são as colunas bytea que NÃO guardam segredo (hash, imagem, resposta em cache): cada uma com o motivo.
// Coluna bytea nova que não está aqui nem no segredo.Registro faz o TestSegredoRegistroCobreTodasAsColunas falhar.
var colunasByteaSemSegredo = map[string]string{
	"stepup_desafios.args_hash":            "hash sha256 dos argumentos que a prova confirma (PERM-19)",
	"stepup_desafios.prova_hash":           "hash sha256 da prova de uso único; a prova em si só vai ao cliente (PERM-19)",
	"sessoes_aparelhos.impressao":          "hash sha256 do identificador aleatório do aparelho (PERM-20)",
	"aprovacao_links.token_hash":           "hash sha256 do token do link de aprovação; o token em si só vai a quem aprova (PERM-18)",
	"aprovacoes.hash_alvo":                 "hash sha256 do que se aprova, para recusar a aprovação se o alvo mudou (PERM-18)",
	"aprovacoes.hash_base":                 "hash sha256 do documento antes da alteração a aprovar (edicao-58)",
	"aprovacao_propostas.hash":             "hash sha256 do documento como ficaria com a alteração recusada (edicao-58)",
	"aprovacao_propostas.hash_base":        "hash sha256 do documento antes da alteração recusada (edicao-58)",
	"plataforma_passkeys.credencial_id":    "identificador público da passkey do dono; a chave privada fica no aparelho (console-55)",
	"plataforma_passkeys.vinculo_senha":    "hash sha256 do hash da senha, só para revogar a passkey quando a senha muda (console-55)",
	"politica_versoes.hash":                "hash sha256 da política publicada, para a trilha de versões (PERM-31)",
	"acesso_log.filtros_hash":              "hash sha256 dos filtros de uma consulta, sem o valor de nenhum (PERM-27)",
	"acesso_log.hash_anterior":             "hash sha256 da linha anterior da cadeia da trilha de acesso (PERM-27)",
	"acesso_log.hash":                      "hash sha256 da linha da trilha de acesso (PERM-27)",
	"acesso_log_cabeca.hash":               "hash sha256 do último elo da cadeia da trilha de acesso (PERM-27)",
	"acesso_log_ancoras.ultimo_hash":       "hash sha256 do último elo do dia na trilha de acesso (PERM-27)",
	"assinaturas.foto":                     "foto da fachada colhida com a assinatura presencial (LX-11)",
	"assinaturas.imagem":                   "imagem da assinatura presencial",
	"chaves_idempotencia.resposta":         "resposta HTTP em cache da criação idempotente",
	"crm_exec_fotos.foto":                  "foto anexada à execução de visita do CRM",
	"email_codigos.codigo_hash":            "hash do código de confirmação",
	"email_supressoes.destinatario_hash":   "hash do destinatário suprimido",
	"entrega_provas.assinatura":            "imagem da assinatura da entrega",
	"entrega_provas.foto":                  "foto da prova de entrega",
	"entrada_xml_anexos.conteudo":          "XML da nota de entrada anexado à compra (documento fiscal, não segredo)",
	"integracoes_oauth_estados.nonce_hash": "hash do nonce do OAuth",
	"leads_config.token_hash":              "hash do token do formulário de captação de leads",
	"mkt_avisos.corpo":                     "corpo do aviso recebido do canal",
	"mkt_etiquetas_lotes.dados":            "PDF das etiquetas",
	"mkt_oauth_estados.nonce_hash":         "hash do nonce do OAuth",
	"pesquisas_satisfacao.token_hash":      "hash do token do link da pesquisa de satisfação",
	"prospeccoes.foto":                     "foto da fachada",
	"telegram_bots.secret_hash":            "hash do segredo do webhook do bot próprio (só o hash fica no banco)",
	"telegram_codigos.hash":                "hash do código de vínculo do Telegram",
}

func TestSegredoRegistroCobreTodasAsColunas(t *testing.T) {
	h := setup(t)
	rows, err := h.db.Sys.Query(context.Background(), `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND data_type = 'bytea' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	noBanco := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		noBanco[n] = true
	}
	registradas := map[string]bool{}
	for _, e := range segredo.Registro() {
		registradas[e.Nome()] = true
		if !noBanco[e.Nome()] {
			t.Errorf("%s está no segredo.Registro mas não existe como coluna bytea", e.Nome())
		}
		if _, dupla := colunasByteaSemSegredo[e.Nome()]; dupla {
			t.Errorf("%s está no registro e na lista de colunas sem segredo", e.Nome())
		}
	}
	var faltam []string
	for n := range noBanco {
		if _, ok := colunasByteaSemSegredo[n]; !registradas[n] && !ok {
			faltam = append(faltam, n)
		}
	}
	sort.Strings(faltam)
	if len(faltam) > 0 {
		t.Fatalf("coluna bytea sem registro de segredo: %v. Se guarda segredo, registre com segredo.Registrar no pacote dela (e teste a rotação); se não, acrescente em colunasByteaSemSegredo com o motivo", faltam)
	}
	for n := range colunasByteaSemSegredo {
		if !noBanco[n] {
			t.Errorf("%s está na lista de colunas sem segredo mas não existe mais", n)
		}
	}
	t.Logf("colunas cifradas registradas: %d", len(registradas))
}

type fotoSeg16 map[string][]byte

// fotografar lê as colunas cifradas registradas (linha a linha) para comparar antes e depois.
func fotografarSeg16(t *testing.T, pool *pgxpool.Pool) fotoSeg16 {
	t.Helper()
	out := fotoSeg16{}
	for _, e := range segredo.Registro() {
		rows, err := pool.Query(context.Background(), fmt.Sprintf(`SELECT "%s"::text, "%s" FROM %s WHERE "%s" IS NOT NULL`, e.PK[0], e.Coluna, e.Tabela, e.Coluna))
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var pk string
			var b []byte
			if err := rows.Scan(&pk, &b); err != nil {
				t.Fatal(err)
			}
			out[e.Nome()+"/"+pk] = b
		}
		rows.Close()
	}
	return out
}

func TestSegredoRecifrarDeUmaChaveParaOutra(t *testing.T) {
	h := setupConsole(t)
	ctx := context.Background()
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	seg2fa, _ := ligarDuasEtapas(t, h, dono) // usuario_2fa: leva 1 byte de formato antes do texto do cofre
	x := novoCenarioWH(t, h, "Cofre Rotacao", 1)
	rec := novoReceptor(t)
	wh := x.criar(t, rec.URL, "venda.criada")
	montarFiscal(t, x.c)
	expect(t, x.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "CSC-HOMOLOG-0123456789ABCDEF", "csc_producao": "CSC-PRODUC-0123456789ABCDEF"})), 200)

	anel := anelSeg16(t)
	pool := h.db.Sys // superusuário: enxerga todas as empresas, como o pool administrativo do comando

	antes := fotografarSeg16(t, pool)
	for _, nome := range []string{"webhooks.segredo_cifrado", "usuario_2fa.segredo", "fiscal_lojas.nfce_csc_cifrado_homologacao", "fiscal_lojas.nfce_csc_cifrado_producao"} {
		achou := false
		for k := range antes {
			achou = achou || strings.HasPrefix(k, nome+"/")
		}
		if !achou {
			t.Fatalf("o cenário deveria ter gravado %s", nome)
		}
	}
	sit, err := segredo.Contar(ctx, pool, anel)
	if err != nil {
		t.Fatal(err)
	}
	if sit.EmAnterior != sit.Total || sit.Total < 4 || sit.NaAtual != 0 || sit.ChaveAtual != 2 || sit.PorChave["1"] != sit.Total {
		t.Fatalf("tudo está na chave 1 antes de recifrar: %+v", sit)
	}

	// simulação: confere e conta, não grava
	rel, err := segredo.Recifrar(ctx, pool, anel, true)
	if err != nil || rel.TotalFalhas() != 0 {
		t.Fatalf("simular: %v %+v", err, rel)
	}
	soma := 0
	for _, c := range rel.Colunas {
		soma += c.Recifrado
	}
	if soma != sit.Total {
		t.Fatalf("a simulação conta %d, havia %d", soma, sit.Total)
	}
	for k, v := range fotografarSeg16(t, pool) {
		if string(v) != string(antes[k]) {
			t.Fatalf("a simulação gravou em %s", k)
		}
	}

	// recifrar tudo; o texto é o mesmo
	rel, err = segredo.Recifrar(ctx, pool, anel, false)
	if err != nil || rel.TotalFalhas() != 0 || rel.Depois == nil || rel.Depois.EmAnterior != 0 || rel.Depois.NaAtual != sit.Total {
		t.Fatalf("recifrar: %v %+v", err, rel)
	}
	depois := fotografarSeg16(t, pool)
	for k, v := range depois {
		if string(v) == string(antes[k]) {
			t.Fatalf("%s não mudou", k)
		}
	}
	// o webhook e o segredo do 2FA abrem com o anel e dão o texto de antes
	abrirSeg16(t, pool, anel, "webhooks", "segredo_cifrado", wh.ID, wh.Segredo)
	abrirSeg16(t, pool, anel, "usuario_2fa", "segredo", "", seg2fa)

	// idempotente: de novo não toca em nada
	rel, err = segredo.Recifrar(ctx, pool, anel, false)
	if err != nil || rel.TotalFalhas() != 0 {
		t.Fatal(err)
	}
	for _, c := range rel.Colunas {
		if c.Recifrado != 0 || c.Pendentes != 0 {
			t.Fatalf("segunda rodada não deveria mexer em %s: %+v", c.Entrada, c)
		}
	}

	// retomável: uma interrupção deixa linhas na chave 1; a rodada seguinte termina só o que falta
	if _, err := pool.Exec(ctx, `UPDATE webhooks SET segredo_cifrado = $1 WHERE id = $2`, antes["webhooks.segredo_cifrado/"+wh.ID], wh.ID); err != nil {
		t.Fatal(err)
	}
	rel, err = segredo.Recifrar(ctx, pool, anel, false)
	if err != nil || rel.TotalFalhas() != 0 {
		t.Fatal(err)
	}
	total := 0
	for _, c := range rel.Colunas {
		total += c.Recifrado
	}
	if total != 1 || rel.Depois.EmAnterior != 0 {
		t.Fatalf("a retomada recifra só a linha que ficou para trás: %d %+v", total, rel.Depois)
	}
	abrirSeg16(t, pool, anel, "webhooks", "segredo_cifrado", wh.ID, wh.Segredo)
}

// Chave anterior ausente: recusa antes de gravar qualquer coisa, com a mensagem que diz o que fazer.
func TestSegredoRecifrarSemAChaveAntigaNaoMexeEmNada(t *testing.T) {
	h := setupConsole(t)
	ctx := context.Background()
	x := novoCenarioWH(t, h, "Cofre Ausente", 1)
	x.criar(t, novoReceptor(t).URL, "venda.criada")
	nova := make([]byte, 32)
	_, _ = rand.Read(nova)
	semAntiga, err := segredo.DaConfiguracaoAnel(segredo.Chaves{Atual: base64.StdEncoding.EncodeToString(nova), AtualID: 2}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	antes := fotografarSeg16(t, h.db.Sys)
	rel, err := segredo.Recifrar(ctx, h.db.Sys, semAntiga, false)
	var ausentes *segredo.ChavesAusentesError
	if err == nil || !errors.As(err, &ausentes) || len(ausentes.IDs) != 1 || ausentes.IDs[0] != 1 || !strings.Contains(err.Error(), "NITROUS_FISCAL_KEYS_ANTERIORES") {
		t.Fatalf("esperava a recusa por chave ausente: %v", err)
	}
	if len(rel.Antes.Ausentes) != 1 {
		t.Fatalf("o relatório diz qual id falta: %+v", rel.Antes)
	}
	for k, v := range fotografarSeg16(t, h.db.Sys) {
		if string(v) != string(antes[k]) {
			t.Fatalf("nada pode ser gravado sem a chave antiga: %s", k)
		}
	}
}

// /readyz e a tela do dono mostram quantos segredos ainda estão em chave anterior.
func TestSegredoReadyzEPainelDoDonoContamChaveAnterior(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	anel := anelSeg16(t)
	h.app.Cofre.Cofre, h.app.Cofre.TTL = anel, 0
	h.app.Cofre.Pool = func(context.Context) (*pgxpool.Pool, error) { return h.db.Sys, nil }

	pronto := func() string {
		r, err := http.Get(h.srv.URL + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 || !strings.HasPrefix(string(b), "ok") {
			t.Fatalf("o pronto continua 200: %d %s", r.StatusCode, b)
		}
		return string(b)
	}
	if !strings.Contains(pronto(), "segredos_em_chave_anterior=1") {
		t.Fatalf("o /readyz precisa contar o segredo em chave anterior: %q", pronto())
	}
	var s struct {
		Cofre struct {
			Disponivel bool           `json:"disponivel"`
			ChaveAtual int            `json:"chave_atual"`
			EmAnterior int            `json:"em_chave_anterior"`
			PorChave   map[string]int `json:"por_chave"`
		}
		Alertas []struct{ Titulo string }
	}
	r := dono.do("GET", "/v1/plataforma/seguranca", nil)
	expect(t, r, 200)
	r.JSON(&s)
	if !s.Cofre.Disponivel || s.Cofre.ChaveAtual != 2 || s.Cofre.EmAnterior != 1 || s.Cofre.PorChave["1"] != 1 {
		t.Fatalf("painel do dono: %s", r.Body)
	}
	if !strings.Contains(string(r.Body), "chave anterior do cofre") {
		t.Fatalf("o painel avisa que falta recifrar: %s", r.Body)
	}
	// depois de recifrar, some o aviso
	if _, err := segredo.Recifrar(context.Background(), h.db.Sys, anel, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pronto(), "segredos_em_chave_anterior") {
		t.Fatal("sem segredo em chave anterior, o /readyz volta ao «ok» simples")
	}
	r = dono.do("GET", "/v1/plataforma/seguranca", nil)
	r.JSON(&s)
	if s.Cofre.EmAnterior != 0 || strings.Contains(string(r.Body), "chave anterior do cofre") {
		t.Fatalf("painel depois de recifrar: %s", r.Body)
	}
}

// abrirSeg16 abre a linha com o anel pelo contexto do registro e confere o texto. pk vazio = a única linha da tabela.
func abrirSeg16(t *testing.T, pool *pgxpool.Pool, anel *segredo.Cofre, tabela, coluna, pk, esperado string) {
	t.Helper()
	var e segredo.Entrada
	for _, x := range segredo.Registro() {
		if x.Tabela == tabela && x.Coluna == coluna {
			e = x
		}
	}
	sel := `"` + strings.Join(append(append([]string{}, e.PK...), e.Extras...), `"::text, "`) + `"::text, "` + coluna + `"`
	q := fmt.Sprintf(`SELECT %s FROM %s`, sel, tabela)
	args := []any{}
	if pk != "" {
		q += fmt.Sprintf(` WHERE "%s"::text = $1`, e.PK[0])
		args = append(args, pk)
	}
	cols := append(append([]string{}, e.PK...), e.Extras...)
	txt := make([]string, len(cols))
	dest := make([]any, 0, len(cols)+1)
	for i := range txt {
		dest = append(dest, &txt[i])
	}
	var cif []byte
	dest = append(dest, &cif)
	if err := pool.QueryRow(context.Background(), q, args...).Scan(dest...); err != nil {
		t.Fatal(err)
	}
	l := segredo.Linha{}
	for i, c := range cols {
		l[c] = txt[i]
	}
	cofre := anel
	if e.Rotulo != "" {
		var err error
		if cofre, err = anel.Derivar(e.Rotulo); err != nil {
			t.Fatal(err)
		}
	}
	got, err := cofre.Decifrar(cif[e.Prefixo:], e.Contexto(l))
	if err != nil || string(got) != esperado {
		t.Fatalf("%s.%s não abriu com o texto de antes: %v", tabela, coluna, err)
	}
	if cif[e.Prefixo] != 2 {
		t.Fatalf("%s.%s ainda na chave %d", tabela, coluna, cif[e.Prefixo])
	}
}
