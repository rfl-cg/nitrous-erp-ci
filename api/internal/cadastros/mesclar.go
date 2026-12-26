package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/pontos"
)

// PermMesclar é a permissão de juntar dois cadastros num só (CAD-01).
const PermMesclar = "cadastros.mesclar"

// MescladoEm aparece na ficha do cadastro absorvido por uma mesclagem.
type MescladoEm struct {
	DestinoID     uuid.UUID `json:"destino_id"`
	DestinoCodigo int64     `json:"destino_codigo"`
	DestinoNome   string    `json:"destino_nome"`
	Em            time.Time `json:"em"`
	Por           string    `json:"por"`
}

// campoMescla é uma linha do comparativo: um ou mais campos do cadastro que o usuário escolhe de qual lado ficam.
type campoMescla struct {
	chave  string
	rotulo string
	json   []string // chaves de PessoaInput que andam juntas (inscrição estadual + isento + contribuinte)
}

var camposMescla = []campoMescla{
	{"nome", "Nome", []string{"nome"}},
	{"razao_social", "Razão social", []string{"razao_social"}},
	{"documento", "CPF / CNPJ", []string{"documento", "tipo_pessoa"}},
	{"rg", "RG", []string{"rg"}},
	{"data_nascimento", "Data de nascimento", []string{"data_nascimento"}},
	{"ie", "Inscrição estadual", []string{"ie", "ie_isento", "tipo_contribuinte"}},
	{"im", "Inscrição municipal", []string{"im"}},
	{"suframa", "Suframa", []string{"suframa"}},
	{"orgao_publico", "Órgão público", []string{"orgao_publico"}},
	{"responsavel", "Responsável", []string{"responsavel"}},
	{"email", "E-mail", []string{"email"}},
	{"telefone", "Telefone", []string{"telefone"}},
	{"celular", "Celular", []string{"celular"}},
	{"fax", "Fax", []string{"fax"}},
	{"site", "Site", []string{"site"}},
	{"vendedor_id", "Vendedor", []string{"vendedor_id"}},
	{"limite_credito", "Limite de crédito", []string{"limite_credito", "permite_exceder_limite"}},
	{"aviso_venda", "Aviso de venda", []string{"aviso_venda"}},
	{"condicao_pagamento_id", "Condição de pagamento", []string{"condicao_pagamento_id"}},
	{"observacoes", "Observações", []string{"observacoes"}},
}

// MesclaCampo é uma linha do comparativo campo a campo.
type MesclaCampo struct {
	Chave     string `json:"chave" doc:"Nome do campo; use em «escolhas» para ficar com o valor do outro cadastro"`
	Rotulo    string `json:"rotulo"`
	Destino   string `json:"destino" doc:"Valor no cadastro mantido"`
	Origem    string `json:"origem" doc:"Valor no cadastro que será absorvido"`
	Diferente bool   `json:"diferente"`
	Padrao    string `json:"padrao" enum:"destino,origem" doc:"Origem do valor quando nada é escolhido: o do cadastro mantido,  ou o do absorvido quando o primeiro está vazio"`
}

// MesclaContagem diz quantas linhas de uma tabela apontam para o cadastro absorvido.
type MesclaContagem struct {
	Tabela     string `json:"tabela"`
	Coluna     string `json:"coluna"`
	Rotulo     string `json:"rotulo"`
	Quantidade int    `json:"quantidade"`
	Acao       string `json:"acao" enum:"religar,religar_sem_conflito,copiar,historico" doc:"religar: transferido ao cadastro mantido; religar_sem_conflito: transferido, exceto o que ele já tem; copiar: acrescentado ao que ele já tem; historico: registro apenas de inclusão, permanece no absorvido"`
}

// MesclaComparativo é a tela de conferência antes de mesclar.
type MesclaComparativo struct {
	Destino  Pessoa           `json:"destino"`
	Origem   Pessoa           `json:"origem"`
	Campos   []MesclaCampo    `json:"campos"`
	Vinculos []MesclaContagem `json:"vinculos"`
	Bloqueio string           `json:"bloqueio,omitempty" required:"false" doc:"Quando preenchido, a mesclagem é recusada e este é o motivo (ex.: documentos diferentes)"`
}

// MesclaEntrada pede a mesclagem de «origem» em «destino» (o cadastro que fica).
type MesclaEntrada struct {
	DestinoID uuid.UUID         `json:"destino_id" doc:"Cadastro que fica"`
	OrigemID  uuid.UUID         `json:"origem_id" doc:"Cadastro absorvido: fica inativo e marcado como mesclado; não é excluído"`
	Escolhas  map[string]string `json:"escolhas,omitempty" required:"false" doc:"campo → «origem» ou «destino». Sem escolha, prevalece o valor do destino e o do absorvido só preenche o que está vazio. Campos: nome, razao_social, documento, rg, data_nascimento, ie, im, suframa, orgao_publico, responsavel, email, telefone, celular, fax, site, vendedor_id, limite_credito, aviso_venda, condicao_pagamento_id, observacoes"`
}

// MesclaLinha é o que aconteceu com uma tabela na mesclagem.
type MesclaLinha struct {
	Tabela    string `json:"tabela"`
	Coluna    string `json:"coluna"`
	Rotulo    string `json:"rotulo"`
	Religadas int    `json:"religadas"`
	Mantidas  int    `json:"mantidas" doc:"Linhas que ficaram no cadastro absorvido por colidirem com uma que o cadastro mantido já tinha"`
}

// MesclaResumo é o resumo guardado em cadastro_mesclagens.
type MesclaResumo struct {
	Linhas             []MesclaLinha `json:"linhas"`
	ContatosJuntados   int           `json:"contatos_juntados"`
	EnderecosJuntados  int           `json:"enderecos_juntados"`
	EtiquetasJuntadas  int           `json:"etiquetas_juntadas"`
	Consentimento      string        `json:"consentimento,omitempty" doc:"O que valeu para o consentimento de promoção por e-mail (vale o mais restritivo)"`
	DocumentoLiberado  bool          `json:"documento_liberado,omitempty" doc:"O absorvido deixou de manter o documento, que agora é do cadastro mantido"`
	CamposDoAbsorvido  []string      `json:"campos_do_absorvido,omitempty"`
	ObservacoesJuntas  bool          `json:"observacoes_juntas,omitempty"`
	PontosTransferidos int           `json:"pontos_transferidos,omitempty" doc:"Saldo de pontos de fidelidade transferido ao cadastro mantido (pode ser negativo)"`
	CadastroOrigemCod  int64         `json:"origem_codigo"`
	CadastroDestinoCod int64         `json:"destino_codigo"`
}

// MesclaResultado é a resposta da mesclagem.
type MesclaResultado struct {
	MesclagemID uuid.UUID    `json:"mesclagem_id"`
	Destino     Pessoa       `json:"destino"`
	Resumo      MesclaResumo `json:"resumo"`
}

// ---------- comparativo ----------

func mapaEntrada(in PessoaInput) map[string]any {
	b, _ := json.Marshal(in)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m) //json:ok volta de um json.Marshal do próprio PessoaInput logo acima: não há texto de fora
	return m
}

func vazioJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case bool:
		return !x
	}
	return false
}

// valorMostrado é o texto do campo para o comparativo.
func valorMostrado(p Pessoa, m map[string]any, c campoMescla) string {
	switch c.chave {
	case "documento":
		return p.DocumentoFormatado
	case "vendedor_id":
		return p.VendedorNome
	case "condicao_pagamento_id":
		if v, _ := m["condicao_pagamento_id"].(string); v != "" {
			return "Definida"
		}
		return ""
	case "orgao_publico":
		if v, _ := m["orgao_publico"].(bool); v {
			return "Sim"
		}
		return ""
	case "ie":
		if v, _ := m["ie_isento"].(bool); v && vazioJSON(m["ie"]) {
			return "Isento"
		}
	case "limite_credito":
		if v, _ := m["limite_credito"].(string); v != "" {
			return "R$ " + br.Moeda(v)
		}
		return ""
	}
	if v, ok := m[c.json[0]].(string); ok {
		return v
	}
	return ""
}

func padraoEscolha(m, mo map[string]any, c campoMescla) string {
	if vazioJSON(m[c.json[0]]) && !vazioJSON(mo[c.json[0]]) {
		return "origem"
	}
	return "destino"
}

// Comparar mostra os dois cadastros lado a lado e o que será religado. Não grava nada.
func (s *Service) Comparar(ctx context.Context, papel Papel, destinoID, origemID uuid.UUID) (MesclaComparativo, error) {
	if err := exigeMesclar(ctx, papel); err != nil {
		return MesclaComparativo{}, err
	}
	var out MesclaComparativo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		d, o, err := carregaPar(ctx, tx, papel, destinoID, origemID, false)
		if err != nil {
			return err
		}
		out.Destino, out.Origem = d, o
		out.Bloqueio = bloqueioMesclagem(d, o)
		md, mo := mapaEntrada(d.PessoaInput), mapaEntrada(o.PessoaInput)
		for _, c := range camposMescla {
			vd, vo := valorMostrado(d, md, c), valorMostrado(o, mo, c)
			classe := acesso.ClasseDaColuna(c.chave) // PERM-17: a comparação é em texto, fora do moldador
			out.Campos = append(out.Campos, MesclaCampo{Chave: c.chave, Rotulo: c.rotulo, Destino: acesso.Texto(ctx, classe, c.chave, vd), Origem: acesso.Texto(ctx, classe, c.chave, vo), Diferente: vd != vo, Padrao: padraoEscolha(md, mo, c)})
		}
		for _, v := range vinculosPessoa {
			if v.Politica == MesclaIgnorar {
				continue
			}
			var n int
			// x:ok sql: tabela e coluna vêm do mapa fechado vinculosPessoa (mesclar_vinculos.go); o valor vai em $1
			if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, v.Tabela, v.Coluna), origemID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				out.Vinculos = append(out.Vinculos, MesclaContagem{Tabela: v.Tabela, Coluna: v.Coluna, Rotulo: v.Rotulo, Quantidade: n, Acao: string(v.Politica)})
			}
		}
		if papel == Cliente {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE matriz_id = $1 AND deleted_at IS NULL`, origemID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				out.Vinculos = append(out.Vinculos, MesclaContagem{Tabela: "pessoas", Coluna: "matriz_id", Rotulo: "Filiais da rede de clientes", Quantidade: n, Acao: string(MesclaReligar)})
			}
		}
		for _, v := range vinculosPolimorficos {
			var n int
			// x:ok sql: tabela, coluna e tipo vêm do mapa fechado vinculosPolimorficos; os valores vão em $1 e $2
			if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1 AND %s = $2`, v.Tabela, v.Coluna, v.Tipo), origemID, v.ValorTipo(papel)).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				out.Vinculos = append(out.Vinculos, MesclaContagem{Tabela: v.Tabela, Coluna: v.Coluna, Rotulo: v.Rotulo, Quantidade: n, Acao: string(MesclaReligar)})
			}
		}
		return nil
	})
	if out.Campos == nil {
		out.Campos = []MesclaCampo{}
	}
	if out.Vinculos == nil {
		out.Vinculos = []MesclaContagem{}
	}
	return out, err
}

func exigeMesclar(ctx context.Context, papel Papel) error {
	if err := perms.Require(ctx, PermMesclar); err != nil {
		return err
	}
	return perms.Require(ctx, papel.perm("editar"))
}

// carregaPar lê os dois cadastros (na mesma ordem de trava, para duas mesclagens ao mesmo tempo não se travarem) e confere se podem ser mesclados.
func carregaPar(ctx context.Context, tx pgx.Tx, papel Papel, destinoID, origemID uuid.UUID, bloquear bool) (d, o Pessoa, err error) {
	if destinoID == origemID {
		return d, o, apperr.InvalidMsg("Escolha dois cadastros diferentes para mesclar.")
	}
	primeiro, segundo := destinoID, origemID
	if segundo.String() < primeiro.String() {
		primeiro, segundo = segundo, primeiro
	}
	pessoas := map[uuid.UUID]Pessoa{}
	for _, id := range []uuid.UUID{primeiro, segundo} {
		p, err := obter(ctx, tx, papel, id, bloquear)
		if err != nil {
			return d, o, err
		}
		pessoas[id] = p
	}
	d, o = pessoas[destinoID], pessoas[origemID]
	if d.Ativo != nil && !*d.Ativo {
		return d, o, apperr.InvalidMsg(fmt.Sprintf("%s #%d está inativ%s: reative-o ou escolha outro cadastro para ser mantido.", papel.Nome(), d.Codigo, map[Papel]string{Cliente: "o", Fornecedor: "o", Transportadora: "a"}[papel]))
	}
	if d.MescladoEm != nil {
		return d, o, apperr.InvalidMsg(fmt.Sprintf("%s #%d já foi mesclado em #%d e não pode receber outro cadastro.", papel.Nome(), d.Codigo, d.MescladoEm.DestinoCodigo))
	}
	if o.MescladoEm != nil {
		return d, o, apperr.InvalidMsg(fmt.Sprintf("%s #%d já foi mesclado em #%d.", papel.Nome(), o.Codigo, o.MescladoEm.DestinoCodigo))
	}
	if papel == Cliente {
		if msg, err := bloqueioRede(ctx, tx, d, o); err != nil {
			return d, o, err
		} else if msg != "" {
			return d, o, apperr.InvalidMsg(msg)
		}
	}
	return d, o, nil
}

// docsDiferentes: os dois têm documento e eles não são o mesmo. É outra pessoa ou empresa, não duplicado; o documento já aparece em
// notas fiscais, então a mesclagem é recusada mesmo com «escolhas».
func docsDiferentes(d, o Pessoa) bool {
	dd, od := br.Doc(d.Documento), br.Doc(o.Documento)
	return dd != "" && od != "" && dd != od
}

func bloqueioMesclagem(d, o Pessoa) string {
	if docsDiferentes(d, o) {
		return "Documentos diferentes: não é possível mesclar. São cadastros de pessoas ou empresas distintas; corrija o documento de um deles antes."
	}
	return ""
}

// bloqueioRede diz quando a rede de clientes (CRED-02: matriz e filiais, pessoas.matriz_id) impede a mesclagem. A filial divide o limite
// com a matriz e a matriz não tem matriz: a mesclagem não pode deixar uma filial de filial nem um cliente matriz de si mesmo.
func bloqueioRede(ctx context.Context, tx pgx.Tx, d, o Pessoa) (string, error) {
	mat := func(p Pessoa) string {
		if p.MatrizID == nil {
			return ""
		}
		return *p.MatrizID
	}
	if mat(d) == o.ID.String() || mat(o) == d.ID.String() {
		return "Um destes clientes é matriz do outro (rede de clientes). Remova a filial da rede antes de mesclar.", nil
	}
	var filiaisD, filiaisO int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE matriz_id = $1), count(*) FILTER (WHERE matriz_id = $2) FROM pessoas
		WHERE matriz_id IN ($1, $2) AND deleted_at IS NULL`, d.ID, o.ID).Scan(&filiaisD, &filiaisO); err != nil {
		return "", err
	}
	if filiaisO > 0 && mat(d) != "" {
		return "O cliente absorvido é matriz de uma rede e o mantido é filial de outra matriz. Remova o cliente mantido da rede dele antes de mesclar.", nil
	}
	if filiaisD > 0 && mat(o) != "" {
		return "O cliente mantido é matriz de uma rede e o absorvido é filial de outra matriz. Remova o absorvido da rede dele antes de mesclar.", nil
	}
	return "", nil
}

// religarRede passa as filiais do absorvido para o cadastro que fica; se o absorvido era filial e o que fica não tem matriz, ele herda a
// matriz. O absorvido sai da rede (inativo, não divide mais o limite). Devolve quantas filiais mudaram de matriz.
func religarRede(ctx context.Context, tx pgx.Tx, destino, origem uuid.UUID) (int, error) {
	tag, err := tx.Exec(ctx, `UPDATE pessoas SET matriz_id = $1, updated_at = now() WHERE matriz_id = $2`, destino, origem)
	if err != nil {
		return 0, fmt.Errorf("religar rede: %w", err)
	}
	filiais := int(tag.RowsAffected())
	if _, err := tx.Exec(ctx, `UPDATE pessoas SET matriz_id = (SELECT matriz_id FROM pessoas WHERE id = $2), updated_at = now()
		WHERE id = $1 AND matriz_id IS NULL AND (SELECT matriz_id FROM pessoas WHERE id = $2) IS NOT NULL`, destino, origem); err != nil {
		return 0, fmt.Errorf("religar rede: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE pessoas SET matriz_id = NULL, updated_at = now() WHERE id = $1 AND matriz_id IS NOT NULL`, origem); err != nil {
		return 0, fmt.Errorf("religar rede: %w", err)
	}
	return filiais, nil
}

// mesclarEntrada monta o cadastro final: o do destino, com as escolhas, o que estava vazio preenchido pelo absorvido e os
// contatos, endereços e campos extras dos dois juntos. Função pura (sem banco).
func mesclarEntrada(d, o Pessoa, escolhas map[string]string) (final PessoaInput, resumo MesclaResumo, err error) {
	validas := map[string]campoMescla{}
	for _, c := range camposMescla {
		validas[c.chave] = c
	}
	for _, k := range slices.Sorted(maps.Keys(escolhas)) {
		v := escolhas[k]
		if _, ok := validas[k]; !ok {
			return final, resumo, apperr.Invalid(map[string]string{"escolhas": "Campo desconhecido: " + k})
		}
		if v != "origem" && v != "destino" {
			return final, resumo, apperr.Invalid(map[string]string{"escolhas": "Escolha «origem» ou «destino» para " + k})
		}
	}
	m, mo := mapaEntrada(d.PessoaInput), mapaEntrada(o.PessoaInput)
	for _, c := range camposMescla {
		lado := escolhas[c.chave]
		if lado == "" {
			lado = padraoEscolha(m, mo, c)
		}
		if lado == "origem" {
			for _, k := range c.json {
				if v, ok := mo[k]; ok {
					m[k] = v
				} else {
					delete(m, k)
				}
			}
			resumo.CamposDoAbsorvido = append(resumo.CamposDoAbsorvido, c.chave)
		}
	}
	// Observações: sem escolha, as duas ficam (a do destino primeiro).
	if escolhas["observacoes"] == "" && !vazioJSON(d.Observacoes) && !vazioJSON(o.Observacoes) && strings.TrimSpace(d.Observacoes) != strings.TrimSpace(o.Observacoes) {
		m["observacoes"] = strings.TrimSpace(d.Observacoes) + fmt.Sprintf("\n\n[Mesclado de #%d] ", o.Codigo) + strings.TrimSpace(o.Observacoes)
		resumo.ObservacoesJuntas = true
	}
	b, _ := json.Marshal(m)
	if err := json.Unmarshal(b, &final); err != nil {
		return final, resumo, err
	}
	final.Contatos, resumo.ContatosJuntados = juntarContatos(d.Contatos, o.Contatos)
	final.Enderecos, resumo.EnderecosJuntados = juntarEnderecos(d.Enderecos, o.Enderecos)
	if len(d.CamposExtras) > 0 || len(o.CamposExtras) > 0 {
		extras := map[string]any{}
		for k, v := range o.CamposExtras {
			extras[k] = v
		}
		for k, v := range d.CamposExtras {
			if !vazioJSON(v) || extras[k] == nil {
				extras[k] = v
			}
		}
		final.CamposExtras = extras
	}
	final.Ativo = d.Ativo
	return final, resumo, nil
}

func chaveContato(c Contato) string {
	v := strings.ToLower(strings.TrimSpace(c.Valor))
	if d := br.Digits(v); len(d) >= 8 {
		v = d
	}
	tipo := ""
	if c.TipoContatoID != nil {
		tipo = c.TipoContatoID.String()
	}
	return tipo + "|" + v
}

// juntarContatos põe os contatos do absorvido depois dos do destino, sem repetir o que já existe.
func juntarContatos(d, o []Contato) ([]Contato, int) {
	out := append([]Contato(nil), d...)
	vistos := map[string]bool{}
	for _, c := range d {
		vistos[chaveContato(c)] = true
	}
	n := 0
	for _, c := range o {
		if strings.TrimSpace(c.Valor) == "" || vistos[chaveContato(c)] {
			continue
		}
		vistos[chaveContato(c)] = true
		c.ID = uuid.Nil
		out = append(out, c)
		n++
	}
	return out, n
}

func chaveEndereco(e Endereco) string {
	return br.Digits(e.CEP) + "|" + br.Normalize(e.Numero) + "|" + br.Normalize(e.Logradouro)
}

// juntarEnderecos põe os endereços do absorvido (nunca como principal) depois dos do destino, sem repetir.
func juntarEnderecos(d, o []Endereco) ([]Endereco, int) {
	out := append([]Endereco(nil), d...)
	vistos := map[string]bool{}
	for _, e := range d {
		vistos[chaveEndereco(e)] = true
	}
	n := 0
	for _, e := range o {
		if chaveEndereco(e) == "||" || vistos[chaveEndereco(e)] {
			continue
		}
		vistos[chaveEndereco(e)] = true
		e.ID, e.Principal = uuid.Nil, false
		out = append(out, e)
		n++
	}
	// destino sem endereço principal: o primeiro passa a ser
	temPrincipal := false
	for _, e := range out {
		temPrincipal = temPrincipal || e.Principal
	}
	if !temPrincipal && len(out) > 0 {
		out[0].Principal = true
	}
	return out, n
}

// ---------- mesclagem ----------

type consentimentoEmail struct {
	consente bool
	decidido bool // alguma vez houve decisão (concedeu ou revogou)
	email    string
}

func leConsentimento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (c consentimentoEmail, err error) {
	var em *time.Time
	err = tx.QueryRow(ctx, `SELECT promo_email_consentimento, promo_email_em, lower(btrim(coalesce(email,''))) FROM pessoas WHERE id = $1`, id).Scan(&c.consente, &em, &c.email)
	c.decidido = c.consente || em != nil
	return c, err
}

// Mesclar junta o cadastro «origem» no «destino»: religa tudo que aponta para a origem, junta contatos, endereços, etiquetas e
// consentimento (vale o mais restritivo), deixa a origem inativa (não apaga) e registra a mesclagem e a auditoria, tudo numa
// transação. Não há desfazer. As notas fiscais já emitidas mantêm o XML original; só o vínculo muda.
func (s *Service) Mesclar(ctx context.Context, papel Papel, in MesclaEntrada) (MesclaResultado, error) {
	if err := exigeMesclar(ctx, papel); err != nil {
		return MesclaResultado{}, err
	}
	pr := authctx.Atual(ctx)
	var out MesclaResultado
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// uma mesclagem mexe em muitas tabelas: não espera trava para sempre nem corre sem limite
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '120s'`); err != nil {
			return err
		}
		d, o, err := carregaPar(ctx, tx, papel, in.DestinoID, in.OrigemID, true)
		if err != nil {
			return err
		}
		if msg := bloqueioMesclagem(d, o); msg != "" {
			return apperr.InvalidMsg(msg)
		}
		final, resumo, err := mesclarEntrada(d, o, in.Escolhas)
		if err != nil {
			return err
		}
		resumo.CadastroOrigemCod, resumo.CadastroDestinoCod = o.Codigo, d.Codigo
		consD, err := leConsentimento(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		consO, err := leConsentimento(ctx, tx, o.ID)
		if err != nil {
			return err
		}

		// O documento passa a ser do destino: o índice único não deixa os dois guardarem o mesmo.
		if final.Documento != "" && br.Doc(final.Documento) == br.Doc(o.Documento) {
			if _, err := tx.Exec(ctx, `UPDATE pessoas SET documento = NULL, updated_at = now() WHERE id = $1`, o.ID); err != nil {
				return err
			}
			resumo.DocumentoLiberado = true
		}
		if err := gravar(ctx, tx, d.ID, d.Codigo, final); err != nil {
			return err
		}

		movidos, err := idsParaBusca(ctx, tx, papel, o.ID)
		if err != nil {
			return err
		}
		if err := religarTudo(ctx, tx, papel, d.ID, o.ID, &resumo); err != nil {
			return err
		}
		if papel == Cliente {
			// FID-03: os pontos acompanham o cadastro que fica (o livro é só de inclusão: transfere por lançamentos)
			levados, err := pontos.Transferir(ctx, tx, o.ID, d.ID, o.Codigo, d.Codigo, pr.Nome)
			if err != nil {
				return err
			}
			resumo.PontosTransferidos = levados
			filiais, err := religarRede(ctx, tx, d.ID, o.ID)
			if err != nil {
				return err
			}
			if filiais > 0 {
				resumo.Linhas = append(resumo.Linhas, MesclaLinha{Tabela: "pessoas", Coluna: "matriz_id", Rotulo: "Filiais da rede de clientes", Religadas: filiais})
			}
		}
		if err := refrescarBusca(ctx, tx, d.ID, movidos); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET foto_key = (SELECT foto_key FROM pessoas WHERE id = $2) WHERE id = $1 AND foto_key IS NULL`, d.ID, o.ID); err != nil {
			return err
		}
		if papel == Cliente {
			if err := juntarConsentimento(ctx, tx, d, o, final.Email, consD, consO, pr.UserID, &resumo); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET ativo = false, updated_at = now() WHERE id = $1`, o.ID); err != nil {
			return err
		}

		var uid *uuid.UUID
		if pr.UserID != uuid.Nil {
			uid = &pr.UserID
		}
		rj, _ := json.Marshal(resumo)
		canal := pr.Canal
		if canal == "" {
			canal = "api"
		}
		if err := tx.QueryRow(ctx, `INSERT INTO cadastro_mesclagens (papel, origem_id, destino_id, por_id, por_nome, canal, resumo) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			string(papel), o.ID, d.ID, uid, pr.Nome, canal, rj).Scan(&out.MesclagemID); err != nil {
			return err
		}

		novo, err := obter(ctx, tx, papel, d.ID, false)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, string(papel), d.ID, "mesclado", map[string]any{
			"origem_id": o.ID, "origem_codigo": o.Codigo, "origem": o.PessoaInput, "antes": d.PessoaInput, "depois": novo.PessoaInput, "resumo": resumo,
		}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, string(papel), o.ID, "mesclado_em", map[string]any{
			"destino_id": d.ID, "destino_codigo": d.Codigo, "destino_nome": d.Nome, "antes": o.PessoaInput, "resumo": resumo,
		}); err != nil {
			return err
		}
		out.Destino, out.Resumo = novo, resumo
		return nil
	})
	if db.Violou(err, db.PGLockIndisponivel, db.PGConsultaCancelada, db.PGDeadlock) {
		return MesclaResultado{}, apperr.Conflict("Há outra operação em andamento nestes cadastros ou a mesclagem excedeu o tempo limite. Nada foi alterado; tente novamente em instantes.")
	}
	return out, err
}

// RecusarMesclado barra o uso de um cadastro já absorvido por uma mesclagem (pedido, compra, lançamento novos): a mensagem aponta
// o cadastro que ficou.
func RecusarMesclado(ctx context.Context, tx pgx.Tx, campo string, ids ...*uuid.UUID) error {
	for _, id := range ids {
		if id == nil {
			continue
		}
		var nome string
		var cod int64
		err := tx.QueryRow(ctx, `SELECT d.nome, d.codigo FROM cadastro_mesclagens m JOIN pessoas d ON d.id = m.destino_id WHERE m.origem_id = $1`, *id).Scan(&nome, &cod)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		return apperr.Invalid(map[string]string{campo: fmt.Sprintf("Este cadastro foi mesclado em %s (#%d). Use o cadastro que foi mantido.", nome, cod)})
	}
	return nil
}

// religarTudo passa para o destino as linhas de cada tabela do mapa, conforme a política dela.
func religarTudo(ctx context.Context, tx pgx.Tx, papel Papel, destino, origem uuid.UUID, resumo *MesclaResumo) error {
	for _, v := range vinculosPessoa {
		switch v.Politica {
		case MesclaReligar:
			// x:ok sql: tabela e coluna vêm do mapa fechado vinculosPessoa; os ids vão em $1 e $2
			tag, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $1 WHERE %s = $2`, v.Tabela, v.Coluna, v.Coluna), destino, origem)
			if err != nil {
				return fmt.Errorf("religar %s.%s: %w", v.Tabela, v.Coluna, err)
			}
			if n := int(tag.RowsAffected()); n > 0 {
				resumo.Linhas = append(resumo.Linhas, MesclaLinha{Tabela: v.Tabela, Coluna: v.Coluna, Rotulo: v.Rotulo, Religadas: n})
			}
		case MesclaReligarSemConflito:
			// x:ok sql: tabela, coluna e condição de colisão são literais do mapa fechado vinculosPessoa (o teste de varredura confere); os ids vão em $1 e $2
			tag, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s t SET %s = $1 WHERE t.%s = $2 AND %s`, v.Tabela, v.Coluna, v.Coluna, v.Colisao), destino, origem)
			if err != nil {
				return fmt.Errorf("religar %s.%s: %w", v.Tabela, v.Coluna, err)
			}
			var ficaram int
			// x:ok sql: tabela e coluna vêm do mapa fechado vinculosPessoa; o id vai em $1
			if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, v.Tabela, v.Coluna), origem).Scan(&ficaram); err != nil {
				return err
			}
			if n := int(tag.RowsAffected()); n > 0 || ficaram > 0 {
				resumo.Linhas = append(resumo.Linhas, MesclaLinha{Tabela: v.Tabela, Coluna: v.Coluna, Rotulo: v.Rotulo, Religadas: n, Mantidas: ficaram})
			}
		case MesclaCopiar:
			if v.Tabela == "cliente_etiqueta_vinculos" {
				tag, err := tx.Exec(ctx, `INSERT INTO cliente_etiqueta_vinculos (tenant_id, cliente_id, etiqueta_id)
					SELECT tenant_id, $1, etiqueta_id FROM cliente_etiqueta_vinculos WHERE cliente_id = $2 ON CONFLICT DO NOTHING`, destino, origem)
				if err != nil {
					return err
				}
				resumo.EtiquetasJuntadas = int(tag.RowsAffected())
			}
		}
	}
	for _, v := range vinculosPolimorficos {
		// x:ok sql: tabela, coluna e tipo vêm do mapa fechado vinculosPolimorficos; os valores vão em $1, $2 e $3
		tag, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $1 WHERE %s = $2 AND %s = $3`, v.Tabela, v.Coluna, v.Coluna, v.Tipo), destino, origem, v.ValorTipo(papel))
		if err != nil {
			return fmt.Errorf("religar %s.%s: %w", v.Tabela, v.Coluna, err)
		}
		if n := int(tag.RowsAffected()); n > 0 {
			resumo.Linhas = append(resumo.Linhas, MesclaLinha{Tabela: v.Tabela, Coluna: v.Coluna, Rotulo: v.Rotulo, Religadas: n})
		}
	}
	sort.SliceStable(resumo.Linhas, func(i, j int) bool { return resumo.Linhas[i].Rotulo < resumo.Linhas[j].Rotulo })
	return nil
}

// juntarConsentimento aplica a regra mais restritiva ao consentimento de promoção por e-mail: quem revogou uma vez (em qualquer dos
// dois) mantém revogado, e o consentimento só vale para o e-mail a que foi dado. O absorvido sai da lista de promoções.
func juntarConsentimento(ctx context.Context, tx pgx.Tx, d, o Pessoa, emailFinal string, consD, consO consentimentoEmail, uid uuid.UUID, resumo *MesclaResumo) error {
	emailFinal = strings.ToLower(strings.TrimSpace(emailFinal))
	revogado := (consD.decidido && !consD.consente) || (consO.decidido && !consO.consente)
	concede := !revogado && emailFinal != "" &&
		((consD.consente && consD.email == emailFinal) || (consO.consente && consO.email == emailFinal))
	atual, err := leConsentimento(ctx, tx, d.ID)
	if err != nil {
		return err
	}
	var usuario *uuid.UUID
	if uid != uuid.Nil {
		usuario = &uid
	}
	registra := func(id uuid.UUID, acao, detalhe string) error {
		_, err := tx.Exec(ctx, `INSERT INTO cliente_consentimentos (cliente_id, acao, origem, detalhe, usuario_id) VALUES ($1, $2, 'mesclagem', $3, $4)`, id, acao, detalhe, usuario)
		return err
	}
	muda := func(id uuid.UUID, valor bool) error {
		_, err := tx.Exec(ctx, `UPDATE pessoas SET promo_email_consentimento = $2, promo_email_origem = 'mesclagem', promo_email_em = now(), promo_email_por = $3,
			promo_email_revisao = promo_email_revisao + 1 WHERE id = $1`, id, valor, usuario)
		return err
	}
	switch {
	case concede && !atual.consente:
		if err := muda(d.ID, true); err != nil {
			return err
		}
		if err := registra(d.ID, "concedido", fmt.Sprintf("Consentimento do cadastro #%d (mesmo e-mail), mesclado em #%d.", o.Codigo, d.Codigo)); err != nil {
			return err
		}
		resumo.Consentimento = "concedido (herdado do cadastro absorvido, mesmo e-mail)"
	case !concede && atual.consente:
		if err := muda(d.ID, false); err != nil {
			return err
		}
		if err := registra(d.ID, "revogado", fmt.Sprintf("Mesclagem com o cadastro #%d: vale o mais restritivo.", o.Codigo)); err != nil {
			return err
		}
		resumo.Consentimento = "revogado (vale o mais restritivo)"
	case atual.consente:
		resumo.Consentimento = "mantido"
	default:
		resumo.Consentimento = "sem consentimento"
	}
	if consO.consente {
		if err := muda(o.ID, false); err != nil {
			return err
		}
		return registra(o.ID, "revogado", fmt.Sprintf("Cadastro mesclado em #%d.", d.Codigo))
	}
	return nil
}
