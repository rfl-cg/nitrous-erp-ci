package contabilidade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// CON-07: exportação dos lançamentos nos leiautes de importação do Domínio Sistemas (Thomson Reuters) e da Alterdata.
//
// Domínio — «Leiaute: Domínio Sistemas com Separador» (https://suporte.dominioatendimento.com/central/faces/solucao.html?codigo=672),
// «Lançamentos Contábeis em Lote»: registro 0000 (CNPJ), 6000 (tipo X = um débito para um crédito) e 6100 (data dd/mm/aaaa, conta
// débito e conta crédito pelo CÓDIGO REDUZIDO, valor com vírgula e 2 casas, código do histórico (0220), complemento, usuário, filial),
// com o 6110 de centro de custos quando há. Separador «|» no começo e no fim da linha, como no arquivo de exemplo da própria central
// (arquivos_exemplos.zip, exemplo_arquivo__lancamento_lote.txt: ASCII, CRLF).
//
// Alterdata — «Importação Personalizada – Texto» do Contábil (https://ajuda.alterdata.com.br/bdcc/como-importar-lancamentos-para-o-sistema-contabil-em-txt-150435497.html):
// uma linha por lançamento, vírgula entre campos e todos entre aspas: código do lançamento automático, conta débito, conta crédito, data
// dd/mm/aaaa, valor com vírgula, código do histórico, complemento, centro de custo débito, centro de custo crédito e número do documento
// (https://ajuda.alterdata.com.br/bdcc/como-importar-lancamentos-no-contabil-84258849.html). O leiaute «Contábil Windows (Wcont)», que o
// próprio Contábil exporta, não é público: não é gerado.
//
// Decisões onde as centrais não dizem (registradas em PENDENCIAS.md; conferir numa importação de teste): codificação Windows-1252 (os
// exemplos são ASCII), complemento de até 250 caracteres, nome do arquivo, e contas e centros pelo código numérico reduzido.

const (
	LayoutDominio    = "dominio"
	LayoutAlterdata  = "alterdata"
	LayoutMapeamento = "mapeamento"
)

var reCodigo = regexp.MustCompile(`^\d{1,9}$`)

const maxComplemento = 250

// ---------- configuração (histórico padrão, filial, centros e códigos reduzidos) ----------

type ContabHistoricos struct {
	Pagar       int `json:"pagar" minimum:"0" maximum:"999999999" doc:"Código do histórico padrão (registro 0220) das contas pagas; 0 = só o complemento"`
	Receber     int `json:"receber" minimum:"0" maximum:"999999999" doc:"Histórico padrão das contas recebidas"`
	NotaSaida   int `json:"nota_saida" minimum:"0" maximum:"999999999" doc:"Histórico padrão das notas de saída"`
	NotaEntrada int `json:"nota_entrada" minimum:"0" maximum:"999999999" doc:"Histórico padrão das notas de entrada"`
}

type ContabLayoutConfig struct {
	Usuario    string            `json:"usuario" maxLength:"40" doc:"Domínio: nome do usuário do lançamento; vazio: quem importa"`
	Historicos ContabHistoricos  `json:"historicos" doc:"Código do histórico padrão por tipo de lançamento"`
	Filiais    map[string]int    `json:"filiais" doc:"loja_id → código da filial no Domínio (vazio: matriz)"`
	Centros    map[string]int    `json:"centros" doc:"centro_custo_id → código do centro de custos no sistema do contador"`
	Reduzidos  map[string]string `json:"reduzidos" doc:"código do de-para (COD_CTA) → código reduzido numérico da conta no sistema do contador"`
}

type ContabLayoutOpcoes struct {
	Lojas   []ContabOpcao `json:"lojas"`
	Centros []ContabOpcao `json:"centros"`
	Contas  []ContabConta `json:"contas"`
}

type ContabOpcao struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type ContabConta struct {
	CodCta    string `json:"cod_cta"`
	NomeCta   string `json:"nome_cta"`
	Reduzido  string `json:"reduzido" doc:"Vazio: vale o próprio COD_CTA, se for numérico"`
	Pendencia bool   `json:"pendencia" doc:"Sem código numérico: o Domínio e a Alterdata recusam"`
}

type ContabLayoutConfigOut struct {
	Config ContabLayoutConfig `json:"config"`
	Opcoes ContabLayoutOpcoes `json:"opcoes"`
}

func configVazia() ContabLayoutConfig {
	return ContabLayoutConfig{Filiais: map[string]int{}, Centros: map[string]int{}, Reduzidos: map[string]string{}}
}

func lerConfigLayout(ctx context.Context, tx pgx.Tx) (ContabLayoutConfig, error) {
	c := configVazia()
	var h, f, ce, r []byte
	err := tx.QueryRow(ctx, `SELECT usuario, historicos, filiais, centros, reduzidos FROM contab_layout_config`).Scan(&c.Usuario, &h, &f, &ce, &r)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	for _, x := range []struct {
		col  []byte
		dest any
		nome string
	}{{h, &c.Historicos, "historicos"}, {f, &c.Filiais, "filiais"}, {ce, &c.Centros, "centros"}, {r, &c.Reduzidos, "reduzidos"}} {
		if err := db.DecodificarJSON(x.col, x.dest, "contab_layout_config."+x.nome); err != nil {
			return c, err
		}
	}
	if c.Filiais == nil {
		c.Filiais = map[string]int{}
	}
	if c.Centros == nil {
		c.Centros = map[string]int{}
	}
	if c.Reduzidos == nil {
		c.Reduzidos = map[string]string{}
	}
	return c, nil
}

// ConfigLayout devolve a configuração e as opções para editá-la (lojas do vínculo, centros de custo e os códigos do de-para).
func (s *Service) ConfigLayout(ctx context.Context) (ContabLayoutConfigOut, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return ContabLayoutConfigOut{}, err
	}
	if _, err := contadorEmpresa(ctx, EscFinanceiro); err != nil {
		return ContabLayoutConfigOut{}, err
	}
	var out ContabLayoutConfigOut
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Config, err = lerConfigLayout(ctx, tx)
		if err != nil {
			return err
		}
		lojasOK, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		if !todas { // vínculo limitado: só as filiais das lojas dele
			visiveis := map[string]bool{}
			for _, id := range lojasOK {
				visiveis[id.String()] = true
			}
			for k := range out.Config.Filiais {
				if !visiveis[k] {
					delete(out.Config.Filiais, k)
				}
			}
		}
		out.Opcoes = ContabLayoutOpcoes{Lojas: []ContabOpcao{}, Centros: []ContabOpcao{}, Contas: []ContabConta{}}
		rows, err := tx.Query(ctx, `SELECT id, nome FROM lojas WHERE ativo AND ($2::boolean OR id = ANY($1::uuid[])) ORDER BY nome`, nuloLojas(lojasOK), todas)
		if err != nil {
			return err
		}
		if out.Opcoes.Lojas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (o ContabOpcao, err error) { err = r.Scan(&o.ID, &o.Nome); return }); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, nome FROM centros_custo WHERE ativo ORDER BY nome`)
		if err != nil {
			return err
		}
		if out.Opcoes.Centros, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (o ContabOpcao, err error) { err = r.Scan(&o.ID, &o.Nome); return }); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT cod_cta, min(nome_cta) FROM (SELECT cod_cta, nome_cta FROM contab_depara UNION ALL SELECT cod_cta, nome_cta FROM contab_contas_apoio) x GROUP BY cod_cta ORDER BY cod_cta`)
		if err != nil {
			return err
		}
		out.Opcoes.Contas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (c ContabConta, err error) { err = r.Scan(&c.CodCta, &c.NomeCta); return })
		if err != nil {
			return err
		}
		for i := range out.Opcoes.Contas {
			c := &out.Opcoes.Contas[i]
			c.Reduzido = out.Config.Reduzidos[c.CodCta]
			c.Pendencia = reduzidoDe(out.Config, c.CodCta) == ""
		}
		return nil
	})
	return out, err
}

// reduzidoDe devolve o código reduzido numérico da conta, ou vazio se não houver.
func reduzidoDe(cfg ContabLayoutConfig, cod string) string {
	if r := strings.TrimSpace(cfg.Reduzidos[cod]); r != "" {
		if reCodigo.MatchString(r) {
			return r
		}
		return ""
	}
	if reCodigo.MatchString(cod) {
		return cod
	}
	return ""
}

// idsDasChaves devolve os ids das chaves de um mapa da configuração (já validados como uuid por SalvarConfigLayout).
func idsDasChaves(m map[string]int) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, uuid.MustParse(k))
	}
	return out
}

// SalvarConfigLayout grava a configuração. Lojas e centros precisam ser da empresa (a RLS esconde os das outras, e aqui se confere).
func (s *Service) SalvarConfigLayout(ctx context.Context, in ContabLayoutConfig) (ContabLayoutConfigOut, error) {
	p, err := contadorEmpresa(ctx, EscArquivos)
	if err != nil {
		return ContabLayoutConfigOut{}, err
	}
	if _, err := contadorEmpresa(ctx, EscFinanceiro); err != nil {
		return ContabLayoutConfigOut{}, err
	}
	in.Usuario = strings.TrimSpace(in.Usuario)
	erros := map[string]string{}
	if strings.ContainsAny(in.Usuario, "|\r\n") {
		erros["usuario"] = "Sem o caractere | nem quebra de linha."
	}
	if in.Filiais == nil {
		in.Filiais = map[string]int{}
	}
	if in.Centros == nil {
		in.Centros = map[string]int{}
	}
	if in.Reduzidos == nil {
		in.Reduzidos = map[string]string{}
	}
	if len(in.Filiais) > 500 || len(in.Centros) > 2000 || len(in.Reduzidos) > 5000 {
		erros["config"] = "Itens demais."
	}
	for k, v := range in.Filiais {
		if _, e := uuid.Parse(k); e != nil || v < 0 || v > 999999999 {
			erros["filiais"] = "Loja ou código inválido."
		}
	}
	for k, v := range in.Centros {
		if _, e := uuid.Parse(k); e != nil || v < 0 || v > 999999999 {
			erros["centros"] = "Centro de custos ou código inválido."
		}
	}
	for k, v := range in.Reduzidos {
		if len(k) == 0 || len(k) > 60 || (strings.TrimSpace(v) != "" && !reCodigo.MatchString(strings.TrimSpace(v))) {
			erros["reduzidos"] = "O código reduzido é numérico (até 9 dígitos)."
		}
	}
	for _, h := range []int{in.Historicos.Pagar, in.Historicos.Receber, in.Historicos.NotaSaida, in.Historicos.NotaEntrada} {
		if h < 0 || h > 999999999 {
			erros["historicos"] = "Código de histórico inválido."
		}
	}
	if len(erros) > 0 {
		return ContabLayoutConfigOut{}, apperr.Invalid(erros)
	}
	for k, v := range in.Reduzidos {
		if t := strings.TrimSpace(v); t == "" {
			delete(in.Reduzidos, k)
		} else {
			in.Reduzidos[k] = t
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojasOK, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		visiveis := map[uuid.UUID]bool{}
		for _, id := range lojasOK {
			visiveis[id] = true
		}
		campos := apperr.Fields{}
		lojasIn := idsDasChaves(in.Filiais)
		if err := db.ConferirIds(ctx, tx, campos, "filiais", db.Lojas, "Loja não encontrada.", lojasIn...); err != nil {
			return err
		}
		if !todas && slices.ContainsFunc(lojasIn, func(id uuid.UUID) bool { return !visiveis[id] }) {
			campos.Add("filiais", "Loja não encontrada.")
		}
		if err := db.ConferirIds(ctx, tx, campos, "centros", db.CentrosCusto, "Centro de custos não encontrado.", idsDasChaves(in.Centros)...); err != nil {
			return err
		}
		if err := campos.Err(); err != nil {
			return err
		}
		if !todas { // as filiais de lojas que o contador não enxerga ficam como estão
			atual, err := lerConfigLayout(ctx, tx)
			if err != nil {
				return err
			}
			for k, v := range atual.Filiais {
				if id, err := uuid.Parse(k); err != nil || !visiveis[id] {
					in.Filiais[k] = v
				}
			}
		}
		h, _ := json.Marshal(in.Historicos)
		f, _ := json.Marshal(in.Filiais)
		c, _ := json.Marshal(in.Centros)
		r, _ := json.Marshal(in.Reduzidos)
		if _, err := tx.Exec(ctx, `INSERT INTO contab_layout_config (tenant_id, usuario, historicos, filiais, centros, reduzidos, atualizado_por) VALUES (app_tenant(), $1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id) DO UPDATE SET usuario = $1, historicos = $2, filiais = $3, centros = $4, reduzidos = $5, atualizado_por = $6, updated_at = now()`, in.Usuario, h, f, c, r, p.Nome); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "contab_layout_config", uuid.Nil, "layout_config_salva", map[string]any{"filiais": len(in.Filiais), "centros": len(in.Centros), "reduzidos": len(in.Reduzidos)})
	})
	if err != nil {
		return ContabLayoutConfigOut{}, err
	}
	return s.ConfigLayout(ctx)
}

// ---------- geração ----------

type ContabLayoutInput struct {
	Competencia string     `json:"competencia" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM"`
	Layout      string     `json:"layout" enum:"dominio,alterdata,mapeamento" doc:"dominio: Domínio Sistemas (lançamentos em lote); alterdata: Alterdata (importação personalizada em texto); mapeamento: o de-para do plano de contas em CSV"`
	LojaID      *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Só os lançamentos desta loja; vazio: todas as lojas do vínculo"`
	Inicio      string     `json:"inicio,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD, dentro da competência; vazio: dia 1"`
	Fim         string     `json:"fim,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD, dentro da competência; vazio: último dia"`
}

// linhaLayout é um lançamento já resolvido para o arquivo: códigos reduzidos, histórico e filial.
type linhaLayout struct {
	lancamento
	DebCod, CredCod string
	HistCod         int
	Filial          int
	Centro          int
}

// limpar deixa o texto seguro para os arquivos TXT: sem caracteres de controle, sem o separador «|» e sem aspas, em uma linha e no
// tamanho do campo. A guarda de fórmula de planilha (apóstrofo antes de = + - @) vale só para CSV: no TXT o apóstrofo iria para o
// histórico do contador.
func limpar(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '|' || r == '"' {
			return ' '
		}
		return r
	}, s)
	return texto.Limitar(texto.UmaLinha(s), maxComplemento)
}

func numOuVazio(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// renderDominio monta o arquivo (UTF-8; o chamador converte para Windows-1252): |0000|cnpj| e, para cada lançamento, |6000|X|||| |6100|...|
// (e o |6110| quando há centro de custos).
func renderDominio(cnpj, usuario string, ls []linhaLayout) string {
	var b strings.Builder
	b.WriteString("|0000|" + cnpj + "|\r\n")
	for _, l := range ls {
		b.WriteString("|6000|X||||\r\n")
		b.WriteString("|6100|" + br.DataBRDe(l.Data) + "|" + l.DebCod + "|" + l.CredCod + "|" + br.VirgulaDe(l.Valor, 2) + "|" + numOuVazio(l.HistCod) + "|" + limpar(l.Hist) + "|" + limpar(usuario) + "|" + numOuVazio(l.Filial) + "||\r\n")
		if l.Centro > 0 {
			deb, cred := "", ""
			if l.CentroLado == "D" {
				deb = fmt.Sprint(l.Centro)
			} else {
				cred = fmt.Sprint(l.Centro)
			}
			b.WriteString("|6110|" + deb + "|" + cred + "|" + br.VirgulaDe(l.Valor, 2) + "|\r\n")
		}
	}
	return b.String()
}

// renderAlterdata monta o texto personalizado: "","deb","cred","data","valor","hist","complemento","ccDeb","ccCred","documento".
func renderAlterdata(ls []linhaLayout) string {
	var b strings.Builder
	q := func(s string) string { return `"` + s + `"` }
	for _, l := range ls {
		ccD, ccC := "", ""
		if l.Centro > 0 {
			if l.CentroLado == "D" {
				ccD = fmt.Sprint(l.Centro)
			} else {
				ccC = fmt.Sprint(l.Centro)
			}
		}
		campos := []string{"", l.DebCod, l.CredCod, br.DataBRDe(l.Data), br.VirgulaDe(l.Valor, 2), numOuVazio(l.HistCod), strings.ReplaceAll(limpar(l.Hist), ",", " "), ccD, ccC, strings.ReplaceAll(limpar(l.Doc), ",", " ")}
		for i := range campos {
			campos[i] = q(campos[i])
		}
		b.WriteString(strings.Join(campos, ",") + "\r\n")
	}
	return b.String()
}

func (s *Service) limitesPeriodo(mes time.Time, in ContabLayoutInput) (ini, fim time.Time, err error) {
	ini, fim = mes, mes.AddDate(0, 1, 0)
	lido := func(campo, v string) (time.Time, bool, error) {
		if strings.TrimSpace(v) == "" {
			return time.Time{}, false, nil
		}
		t, ok := br.DataISOEm(v, mes.Location())
		if !ok || t.Before(mes) || !t.Before(mes.AddDate(0, 1, 0)) {
			return t, false, apperr.Invalid(map[string]string{campo: "Use uma data AAAA-MM-DD dentro da competência."})
		}
		return t, true, nil
	}
	if t, ok, e := lido("inicio", in.Inicio); e != nil {
		return ini, fim, e
	} else if ok {
		ini = t
	}
	if t, ok, e := lido("fim", in.Fim); e != nil {
		return ini, fim, e
	} else if ok {
		fim = t.AddDate(0, 0, 1)
	}
	if !ini.Before(fim) {
		return ini, fim, apperr.Invalid(map[string]string{"fim": "O fim vem depois do início."})
	}
	return ini, fim, nil
}

// montarLayout escreve o arquivo do leiaute em Windows-1252 e, se algum caractere não couber nele, acrescenta o aviso às pendências
// (só se sabe quantos depois de converter).
func montarLayout(layout, cnpj, usuario string, ls []linhaLayout, pend []sped.PendenciaSPED) (conteudo []byte, formato string, _ []sped.PendenciaSPED) {
	var trocados int
	if layout == LayoutDominio {
		conteudo, trocados = texto.Windows1252(renderDominio(cnpj, usuario, ls))
		formato = "Domínio Sistemas: lançamentos contábeis em lote (registros 0000, 6000, 6100 e 6110), Windows-1252"
	} else {
		conteudo, trocados = texto.Windows1252(renderAlterdata(ls))
		formato = "Alterdata Contábil: importação personalizada em texto (10 colunas), Windows-1252"
	}
	if trocados > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "caracteres_substituidos", Texto: fmt.Sprintf("%d caractere(s) dos históricos não existem no Windows-1252 e foram substituídos por «?» no arquivo.", trocados)})
	}
	return conteudo, formato, pend
}

// GerarLayout gera a exportação no leiaute escolhido (Domínio, Alterdata) ou o CSV do mapeamento do plano de contas. Pendências
// bloqueantes (conta sem de-para ou sem código numérico, CNPJ ausente, nada no período) impedem o arquivo e ficam registradas.
func (s *Service) GerarLayout(ctx context.Context, in ContabLayoutInput) (ContabGeracao, error) {
	p, err := contadorEmpresa(ctx, EscArquivos)
	if err != nil {
		return ContabGeracao{}, err
	}
	mes, err := s.mesDe(in.Competencia)
	if err != nil {
		return ContabGeracao{}, err
	}
	if in.Layout == LayoutMapeamento {
		return s.gerarMapeamento(ctx, p.Tipo, p.Nome, mes)
	}
	if in.Layout != LayoutDominio && in.Layout != LayoutAlterdata {
		return ContabGeracao{}, apperr.Invalid(map[string]string{"layout": "Escolha dominio, alterdata ou mapeamento."})
	}
	if err := perms.Require(ctx, "financeiro.pagar.ver|financeiro.receber.ver|fiscal.notas.ver"); err != nil {
		return ContabGeracao{}, apperr.Forbidden("A empresa não liberou leitura do financeiro nem das notas.")
	}
	ini, fim, err := s.limitesPeriodo(mes, in)
	if err != nil {
		return ContabGeracao{}, err
	}
	var g ContabGeracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *in.LojaID); err != nil {
				return err
			}
		}
		lancs, semMapa, err := coletarLancamentos(ctx, tx, filtroLanc{Ini: ini, Fim: fim, Loja: in.LojaID})
		if err != nil {
			return err
		}
		cfg, err := lerConfigLayout(ctx, tx)
		if err != nil {
			return err
		}
		cnpj := ""
		if in.Layout == LayoutDominio {
			cnpj, err = cnpjDaEmpresa(ctx, tx, in.LojaID)
			if err != nil {
				return err
			}
		}
		linhas, pend := resolverLayout(in.Layout, cfg, lancs, semMapa, cnpj)
		var deb, cred, total decimal.Decimal
		for _, l := range linhas {
			deb, cred, total = deb.Add(l.Valor), cred.Add(l.Valor), total.Add(l.Valor)
		}
		conteudo, formato, pend := montarLayout(in.Layout, cnpj, cfg.Usuario, linhas, pend)
		bloq := sped.Bloqueantes(pend)
		id := uuid.Must(uuid.NewV7())
		nome, chave, ext := "", "", ".txt"
		if bloq == 0 {
			sufixo := mes.Format("200601")
			if in.Layout == LayoutDominio {
				nome = fmt.Sprintf("Dominio_Lancamentos_%s_%s%s", cnpj, sufixo, ext)
			} else {
				nome = fmt.Sprintf("Alterdata_Lancamentos_%s%s", sufixo, ext)
			}
			chave = fmt.Sprintf("contabilidade/%s/%s", id, nome)
		}
		tipo := "exportacao_" + in.Layout
		resumo := map[string]any{"lancamentos": len(linhas), "valor_total": total.StringFixed(2), "total_debitos": deb.StringFixed(2), "total_creditos": cred.StringFixed(2),
			"formato": formato, "contas_sem_depara": len(semMapa), "bloqueantes": bloq, "avisos": len(pend) - bloq, "periodo": ini.Format("2006-01-02") + " a " + fim.AddDate(0, 0, -1).Format("2006-01-02")}
		if pend == nil {
			pend = []sped.PendenciaSPED{}
		}
		g = ContabGeracao{ID: id, Tipo: tipo, Competencia: mes.Format("2006-01"), LojaID: in.LojaID, NomeArquivo: nome, Pendencias: pend, Resumo: resumo, AtorNome: p.Nome, CriadoEm: time.Now(), Bloqueantes: bloq, Avisos: len(pend) - bloq}
		if bloq == 0 {
			if err := s.st.Put(ctx, chave, conteudo); err != nil {
				return err
			}
			g.Gerado, g.SHA256, g.Bytes = true, token.HashHexDe(conteudo), int64(len(conteudo))
		}
		if err := inserirGeracao(ctx, tx, g, mes, chave, p.Tipo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "contab_geracao", id, "exportacao_layout_gerada", map[string]any{"layout": in.Layout, "competencia": g.Competencia, "lancamentos": len(linhas), "gerado": g.Gerado, "bloqueantes": bloq})
	})
	return g, err
}

// resolverLayout aplica o de-para, os códigos reduzidos, o histórico padrão, a filial e o centro de custos e levanta as pendências.
func resolverLayout(layout string, cfg ContabLayoutConfig, lancs []lancamento, semMapa map[string]bool, cnpj string) ([]linhaLayout, []sped.PendenciaSPED) {
	var pend []sped.PendenciaSPED
	semDepara, naoNumerica, semCentro := map[string]bool{}, map[string]bool{}, map[string]bool{}
	semHist := map[string]bool{}
	semFilial := map[string]bool{}
	ignorados := 0
	var out []linhaLayout
	resolve := func(c contaLanc) string {
		if c.Cod == "" {
			semDepara[c.Rotulo] = true
			return ""
		}
		r := reduzidoDe(cfg, c.Cod)
		if r == "" {
			naoNumerica[c.Cod] = true
		}
		return r
	}
	for _, l := range lancs {
		if l.Valor.Sign() <= 0 {
			ignorados++ // valor zero ou negativo não é lançamento
			continue
		}
		x := linhaLayout{lancamento: l}
		x.DebCod, x.CredCod = resolve(l.Deb), resolve(l.Cred)
		switch l.Tipo {
		case lancPagar:
			x.HistCod = cfg.Historicos.Pagar
		case lancReceber:
			x.HistCod = cfg.Historicos.Receber
		case lancNotaSaida:
			x.HistCod = cfg.Historicos.NotaSaida
		case lancNotaEntrada:
			x.HistCod = cfg.Historicos.NotaEntrada
		}
		if x.HistCod == 0 {
			semHist[l.Tipo] = true
		}
		if l.CentroID != nil {
			if c, ok := cfg.Centros[l.CentroID.String()]; ok && c > 0 {
				x.Centro = c
			} else {
				semCentro[l.CentroID.String()] = true
				x.CentroLado = ""
			}
		}
		if layout == LayoutDominio && l.LojaID != nil {
			if f, ok := cfg.Filiais[l.LojaID.String()]; ok {
				x.Filial = f
			} else {
				semFilial[l.LojaID.String()] = true
			}
		}
		out = append(out, x)
	}
	lista := func(m map[string]bool) string {
		ks := make([]string, 0, len(m))
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		if len(ks) > 5 {
			return strings.Join(ks[:5], "; ") + fmt.Sprintf(" e mais %d", len(ks)-5)
		}
		return strings.Join(ks, "; ")
	}
	if len(out) == 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "sem_lancamentos", Texto: "Não há lançamentos no período e nas lojas escolhidos."})
	}
	if layout == LayoutDominio && len(cnpj) != 14 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "sem_cnpj", Texto: "O registro 0000 do Domínio exige o CNPJ da empresa:  a loja não tem CNPJ de 14 posições no cadastro."})
	}
	if ignorados > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "valor_zerado", Texto: fmt.Sprintf("%d lançamento(s) com valor zero ou negativo não foram incluídos no arquivo.", ignorados)})
	}
	if len(semDepara) > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "conta_sem_depara", Texto: fmt.Sprintf("%d conta(s) sem código do contador no de-para (aba Plano de contas): %s.", len(semDepara), lista(semDepara)), Referencia: "Plano de contas"})
	}
	if len(naoNumerica) > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "conta_sem_reduzido", Texto: fmt.Sprintf("O sistema do contador importa pelo código reduzido (numérico) da conta; falta informá-lo para: %s.", lista(naoNumerica)), Referencia: "Exportações › Códigos do contador"})
	}
	if len(semHist) > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "sem_historico_padrao", Texto: "Sem código de histórico padrão para: " + lista(semHist) + ". O arquivo contém apenas o complemento (descrição).", Referencia: "Exportações › Códigos do contador"})
	}
	if len(semCentro) > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "centro_sem_codigo", Texto: fmt.Sprintf("%d centro(s) de custo sem código no sistema do contador: o rateio não é incluído no arquivo.", len(semCentro)), Referencia: "Exportações › Códigos do contador"})
	}
	if len(semFilial) > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "loja_sem_filial", Texto: fmt.Sprintf("%d loja(s) sem código de filial: os lançamentos são exportados sem filial (matriz).", len(semFilial)), Referencia: "Exportações › Códigos do contador"})
	}
	return out, pend
}

// cnpjDaEmpresa devolve o CNPJ (14 posições, sem pontuação; o alfanumérico mantém as letras) da loja escolhida ou, sem escolha, o da
// loja mais antiga ativa (a matriz).
func cnpjDaEmpresa(ctx context.Context, tx pgx.Tx, loja *uuid.UUID) (string, error) {
	var c string
	err := tx.QueryRow(ctx, `SELECT coalesce(cnpj, '') FROM lojas WHERE ($1::uuid IS NULL AND ativo) OR id = $1 ORDER BY created_at LIMIT 1`, loja).Scan(&c)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return br.DocCNPJ(c), err
}

// gerarMapeamento exporta o de-para do plano de contas com o código reduzido: o mesmo CSV da aba «Plano de contas» (CT-06), que volta pela
// importação dele, com uma coluna a mais.
func (s *Service) gerarMapeamento(ctx context.Context, atorTipo, atorNome string, mes time.Time) (ContabGeracao, error) {
	d, err := s.DePara(ctx)
	if err != nil {
		return ContabGeracao{}, err
	}
	var g ContabGeracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := lerConfigLayout(ctx, tx)
		if err != nil {
			return err
		}
		semRed, linhas := 0, len(d.Contas)+len(d.Apoio)
		conteudo := montarCSVDePara(d, colunaCSV{"codigo_reduzido", func(codCta string) string {
			if codCta == "" {
				return ""
			}
			red := reduzidoDe(cfg, codCta)
			if red == "" {
				semRed++
			}
			return red
		}})
		id := uuid.Must(uuid.NewV7())
		nome := fmt.Sprintf("mapeamento_plano_de_contas_%s.csv", mes.Format("200601"))
		chave := fmt.Sprintf("contabilidade/%s/%s", id, nome)
		if err := s.st.Put(ctx, chave, conteudo); err != nil {
			return err
		}
		resumo := map[string]any{"linhas": linhas, "mapeadas": d.Mapeadas, "sem_codigo_reduzido": semRed, "formato": "CSV: origem; código na empresa; nome; COD_CTA do contador; nome; código reduzido"}
		g = ContabGeracao{ID: id, Tipo: "mapeamento_plano", Competencia: mes.Format("2006-01"), NomeArquivo: nome, Gerado: true, SHA256: token.HashHexDe(conteudo), Bytes: int64(len(conteudo)), Pendencias: []sped.PendenciaSPED{}, Resumo: resumo, AtorNome: atorNome, CriadoEm: time.Now()}
		if err := inserirGeracao(ctx, tx, g, mes, chave, atorTipo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "contab_geracao", id, "exportacao_layout_gerada", map[string]any{"layout": LayoutMapeamento, "competencia": g.Competencia})
	})
	return g, err
}
