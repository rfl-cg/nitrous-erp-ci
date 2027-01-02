package contabilidade

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// CT-09. Duas partes:
//  1. O checklist do fechamento: o que costuma ficar para trás no mês, calculado na hora a partir dos dados da empresa (nota sem XML,
//     compra sem entrada, linha de extrato sem conciliar, de-para faltando, SPED com pendência...). Cada item diz onde corrigir.
//  2. As pendências do contador com a empresa: pedido, conversa e baixa, com a marca «impede o SPED e o fechamento».

// ---------- Checklist ----------

type ContabChecklistItem struct {
	Codigo      string `json:"codigo"`
	Titulo      string `json:"titulo"`
	Detalhe     string `json:"detalhe"`
	Quantidade  int    `json:"quantidade" doc:"Quantos registros precisam de atenção; 0 = em ordem"`
	Status      string `json:"status" enum:"ok,aviso,pendente" doc:"pendente impede o fechamento e o SPED; aviso só chama a atenção"`
	AbaPortal   string `json:"aba_portal" doc:"Aba do portal do contador onde se resolve ou se confere (vazio: só a empresa resolve)"`
	RotaEmpresa string `json:"rota_empresa" doc:"Tela da empresa onde corrigir (a empresa abre no sistema dela)"`
}

type ContabChecklist struct {
	Competencia string                `json:"competencia"`
	Itens       []ContabChecklistItem `json:"itens"`
	Pendentes   int                   `json:"pendentes" doc:"Itens que impedem o fechamento"`
	Avisos      int                   `json:"avisos"`
	Pronto      bool                  `json:"pronto" doc:"Nenhum item pendente"`
}

func item(cod, titulo, detalhe string, qtd int, gravidade, aba, rota string) ContabChecklistItem {
	st := "ok"
	if qtd > 0 {
		st = gravidade
	}
	return ContabChecklistItem{Codigo: cod, Titulo: titulo, Detalhe: detalhe, Quantidade: qtd, Status: st, AbaPortal: aba, RotaEmpresa: rota}
}

// Checklist monta o checklist do mês. O contador (com o escopo de notas ou arquivos) e a empresa (config.contabilidade) leem o mesmo.
func (s *Service) Checklist(ctx context.Context, competencia string) (ContabChecklist, error) {
	if p, ok := authctx.From(ctx); ok && p.Tipo == "contador" {
		if _, err := contadorEmpresa(ctx, EscNotas+"|"+EscArquivos+"|"+EscFinanceiro+"|"+EscPendencias); err != nil {
			return ContabChecklist{}, err
		}
	} else if err := perms.Require(ctx, PermEmpresa); err != nil {
		return ContabChecklist{}, err
	}
	mes, err := s.mesDe(competencia)
	if err != nil {
		return ContabChecklist{}, err
	}
	out := ContabChecklist{Competencia: mes.Format("2006-01"), Itens: []ContabChecklistItem{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Itens, err = montarChecklist(ctx, tx, mes)
		return err
	})
	for _, i := range out.Itens {
		switch i.Status {
		case "pendente":
			out.Pendentes++
		case "aviso":
			out.Avisos++
		}
	}
	out.Pronto = out.Pendentes == 0
	return out, err
}

func montarChecklist(ctx context.Context, tx pgx.Tx, mes time.Time) ([]ContabChecklistItem, error) {
	ini, fim := mes.Format("2006-01-02"), mes.AddDate(0, 1, 0).Format("2006-01-02")
	q := func(sql string, args ...any) (int, error) {
		var n int
		err := tx.QueryRow(ctx, sql, args...).Scan(&n)
		return n, err
	}
	var itens []ContabChecklistItem

	semXML, err := q(`SELECT count(*) FROM notas_compras WHERE deleted_at IS NULL AND tipo = 'nfe' AND xml = '' AND emissao >= $1::date AND emissao < $2::date`, ini, fim)
	if err != nil {
		return nil, err
	}
	itens = append(itens, item("notas_sem_xml", "Notas de entrada sem XML", "Nota de entrada lançada manualmente: o SPED precisa dos itens (C170). "+texto.Plural(semXML, "nota", "notas")+" no mês.", semXML, "pendente", "", "/fiscal/importar-xml"))

	semEntrada, err := q(`SELECT count(*) FROM notas_compras n WHERE n.deleted_at IS NULL AND n.tipo = 'nfe' AND n.emissao >= $1::date AND n.emissao < $2::date
		AND NOT EXISTS (SELECT 1 FROM compras c WHERE c.deleted_at IS NULL AND c.nfe_chave = n.chave)`, ini, fim)
	if err != nil {
		return nil, err
	}
	itens = append(itens, item("compras_sem_entrada", "Notas recebidas sem compra lançada", "A nota foi recebida, mas não foi registrada como compra: o estoque e o contas a pagar não foram atualizados. "+texto.Plural(semEntrada, "nota", "notas")+".", semEntrada, "aviso", "", "/fiscal/notas-compras"))

	extrato, err := q(`SELECT count(*) FROM extrato_linhas WHERE situacao = 'pendente' AND data >= $1::date AND data < $2::date`, ini, fim)
	if err != nil {
		return nil, err
	}
	itens = append(itens, item("extrato_nao_conciliado", "Linhas do extrato sem conciliar", "Movimento do banco sem lançamento vinculado: "+texto.Plural(extrato, "linha", "linhas")+" no mês.", extrato, "aviso", "", "/financeiro/conciliacao"))

	// de-para: contas do plano e contas bancárias que tiveram baixa no mês sem código do contador, e as contas de apoio que a exportação usa
	faltam := 0
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (
			SELECT DISTINCT l.plano_conta_id FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
			  WHERE b.data >= $1::date AND b.data < $2::date AND b.estornada_em IS NULL AND l.deleted_at IS NULL
			    AND NOT EXISTS (SELECT 1 FROM contab_depara d WHERE d.plano_conta_id = l.plano_conta_id)) x`, ini, fim).Scan(&faltam); err != nil {
		return nil, err
	}
	bancos, err := q(`SELECT count(DISTINCT b.conta_id) FROM lancamento_baixas b JOIN contas_bancarias cb ON cb.id = b.conta_id
		WHERE b.data >= $1::date AND b.data < $2::date AND b.estornada_em IS NULL AND cb.codigo_contabil = ''
		AND NOT EXISTS (SELECT 1 FROM contab_depara d WHERE d.conta_bancaria_id = b.conta_id)`, ini, fim)
	if err != nil {
		return nil, err
	}
	apoio, err := q(`SELECT count(*) FROM unnest(ARRAY['clientes','fornecedores','receita_vendas','compras_estoque']) k WHERE NOT EXISTS (SELECT 1 FROM contab_contas_apoio a WHERE a.chave = k)`)
	if err != nil {
		return nil, err
	}
	itens = append(itens, item("depara_faltando", "Contas sem de-para", fmt.Sprintf("Sem o código do plano do contador: %s do plano, %s e %s de apoio.", texto.Plural(faltam, "conta", "contas"), texto.Plural(bancos, "conta bancária", "contas bancárias"), texto.Plural(apoio, "conta", "contas")),
		faltam+bancos+apoio, "aviso", "plano", ""))

	// SPED: o último de cada tipo, com a parte das pendências da empresa recalculada agora
	spedItem := func(cod, titulo, tipo, ja string) error {
		n, gerado, achou, err := bloqueantesVivos(ctx, tx, tipo, mes)
		switch {
		case err != nil:
			return err
		case !achou:
			itens = append(itens, item(cod, titulo, "Ainda não foi "+ja+" neste mês.", 1, "aviso", "sped", ""))
		case n == 0 && !gerado:
			itens = append(itens, item(cod, titulo, "O último arquivo ficou bloqueado e as pendências foram resolvidas: gere novamente.", 1, "aviso", "sped", ""))
		default:
			itens = append(itens, item(cod, titulo, texto.Plural(n, "pendência bloqueia", "pendências bloqueiam")+" o último arquivo gerado.", n, "pendente", "sped", ""))
		}
		return nil
	}
	if err := spedItem("sped_icms", "SPED EFD ICMS/IPI", "sped_icms_ipi", "gerado"); err != nil {
		return nil, err
	}
	var crt3 int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_lojas WHERE crt = 3`).Scan(&crt3); err != nil {
		return nil, err
	}
	if crt3 > 0 {
		if err := spedItem("sped_contrib", "EFD Contribuições", "sped_contribuicoes", "gerada"); err != nil {
			return nil, err
		}
	}

	var rascunho, incertas int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'rascunho'), count(*) FILTER (WHERE emissao_incerta OR status = 'rejeitada') FROM notas_fiscais
		WHERE deleted_at IS NULL AND ambiente = 1 AND emissao >= $1::date AND emissao < $2::date`, ini, fim).Scan(&rascunho, &incertas); err != nil {
		return nil, err
	}
	itens = append(itens, item("notas_em_digitacao", "Notas em digitação", texto.Plural(rascunho, "nota", "notas")+" ainda em rascunho no mês.", rascunho, "aviso", "", "/fiscal/nfe"))
	itens = append(itens, item("notas_incertas", "Notas rejeitadas ou com situação incerta", texto.Plural(incertas, "nota", "notas")+" na SEFAZ.", incertas, "aviso", "", "/fiscal/nfe"))

	abertas, err := q(`SELECT count(*) FROM contab_pendencias WHERE competencia = $1::date AND status <> 'resolvida' AND bloqueia`, ini)
	if err != nil {
		return nil, err
	}
	itens = append(itens, item("pendencias_bloqueiam", "Pendências com a empresa que impedem o fechamento", texto.Plural(abertas, "pendência aberta", "pendências abertas")+" com a marca «impede o SPED e o fechamento».", abertas, "pendente", "pendencias", "/configuracoes/contabilidade"))
	return itens, nil
}

// bloqueantesVivos devolve as pendências bloqueantes do último arquivo gerado do tipo, mas com a parte «pendência com a empresa»
// recalculada agora: baixar (ou abrir) uma pendência muda o resultado sem precisar gerar o arquivo de novo.
// achou = false quando nunca foi gerado; gerado = o último tem arquivo.
func bloqueantesVivos(ctx context.Context, tx pgx.Tx, tipo string, mes time.Time) (n int, gerado, achou bool, err error) {
	var bq *int
	var marca *bool
	err = tx.QueryRow(ctx, `SELECT arquivo <> '', (resumo->>'bloqueantes')::int, (resumo->>'bloq_pendencia')::boolean FROM contab_geracoes
		WHERE tipo = $1 AND competencia = $2::date ORDER BY created_at DESC LIMIT 1`, tipo, mes.Format("2006-01-02")).Scan(&gerado, &bq, &marca)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	if bq != nil {
		n = *bq
	}
	if marca != nil { // arquivos gerados antes da marca ficam como estão
		if *marca {
			n--
		}
		abertas, err := pendenciasQueBloqueiam(ctx, tx, mes)
		if err != nil {
			return 0, false, false, err
		}
		if abertas > 0 {
			n++
		}
	}
	return max(n, 0), gerado, true, nil
}

// pendenciasQueBloqueiam conta as pendências abertas do mês marcadas como impeditivas (SPED e fechamento).
func pendenciasQueBloqueiam(ctx context.Context, tx pgx.Tx, mes time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM contab_pendencias WHERE competencia = $1::date AND status <> 'resolvida' AND bloqueia`, mes.Format("2006-01-02")).Scan(&n)
	return n, err
}

func pendBloqueante(n int) sped.PendenciaSPED {
	return sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "pendencia_contador", Texto: texto.Plural(n, "pendência aberta com a empresa impede", "pendências abertas com a empresa impedem") + " o arquivo (aba Pendências)."}
}

// ---------- Pendências contador ↔ empresa ----------

type ContabPendMsg struct {
	ID        uuid.UUID `json:"id"`
	AutorTipo string    `json:"autor_tipo" enum:"contador,empresa"`
	AutorNome string    `json:"autor_nome"`
	Texto     string    `json:"texto"`
	CriadoEm  time.Time `json:"criado_em"`
}

type ContabPendencia struct {
	ID            uuid.UUID       `json:"id"`
	Competencia   string          `json:"competencia"`
	Tipo          string          `json:"tipo" enum:"nota,lancamento,cadastro,documento,outro"`
	Referencia    string          `json:"referencia"`
	Titulo        string          `json:"titulo"`
	Bloqueia      bool            `json:"bloqueia" doc:"Impede o SPED e o fechamento enquanto estiver aberta"`
	Status        string          `json:"status" enum:"aberta,respondida,resolvida"`
	CriadaPor     string          `json:"criada_por" enum:"contador,empresa"`
	CriadaPorNome string          `json:"criada_por_nome"`
	ResolvidaEm   *time.Time      `json:"resolvida_em"`
	ResolvidaPor  string          `json:"resolvida_por"`
	CriadoEm      time.Time       `json:"criado_em"`
	Mensagens     []ContabPendMsg `json:"mensagens"`
	Anexos        []ContabAnexo   `json:"anexos" doc:"Arquivos dos dois lados; fazem parte da conversa e não são excluídos"`
}

type ContabAnexo struct {
	ID       uuid.UUID `json:"id"`
	Nome     string    `json:"nome"`
	Tamanho  int64     `json:"tamanho"`
	CriadoEm time.Time `json:"criado_em"`
}

type ContabPendenciaInput struct {
	Competencia string `json:"competencia" pattern:"^\\d{4}-\\d{2}$" jsonschema:"mês da pendência, AAAA-MM"`
	Tipo        string `json:"tipo" enum:"nota,lancamento,cadastro,documento,outro" jsonschema:"nota, lancamento, cadastro, documento ou outro"`
	Referencia  string `json:"referencia,omitempty" required:"false" maxLength:"120" doc:"Número da nota, do lançamento ou nome do cadastro" jsonschema:"Número da nota, do lançamento ou nome do cadastro"`
	Titulo      string `json:"titulo" minLength:"3" maxLength:"120" jsonschema:"título curto da pendência (3 a 120 caracteres)"`
	Mensagem    string `json:"mensagem,omitempty" required:"false" maxLength:"2000" jsonschema:"detalhe do que o contador precisa conferir (até 2000 caracteres)"`
	Bloqueia    bool   `json:"bloqueia,omitempty" required:"false" doc:"Impede o SPED e o fechamento enquanto aberta" jsonschema:"Impede o SPED e o fechamento enquanto aberta"`
}

type PendenciasQuery struct {
	Competencia string `query:"competencia" pattern:"^(\\d{4}-\\d{2})?$" doc:"AAAA-MM; vazio: todas"`
	Status      string `query:"status" enum:"aberta,respondida,resolvida,abertas," doc:"abertas = aberta ou respondida"`
}

type ContabMsgInput struct {
	Texto string `json:"texto" minLength:"1" maxLength:"2000"`
}

// lado devolve «contador» ou «empresa» e exige a permissão de cada um.
func (s *Service) ladoPendencia(ctx context.Context, escrita bool) (string, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return "", err
	}
	if p.Tipo == "contador" {
		if _, err := contador(ctx); err != nil {
			return "", err
		}
		if p.TenantID == uuid.Nil {
			return "", apperr.Forbidden("Escolha uma empresa da carteira primeiro.")
		}
		if !p.Can(EscPendencias) {
			return "", apperr.Forbidden("A empresa não liberou as pendências para o contador.")
		}
		return "contador", nil
	}
	if err := perms.Require(ctx, PermEmpresa); err != nil {
		return "", err
	}
	return "empresa", nil
}

func (s *Service) ListarPendencias(ctx context.Context, q PendenciasQuery) ([]ContabPendencia, error) {
	if _, err := s.ladoPendencia(ctx, false); err != nil {
		return nil, err
	}
	var comp *string
	if strings.TrimSpace(q.Competencia) != "" {
		m, err := s.mesDe(q.Competencia)
		if err != nil {
			return nil, err
		}
		c := m.Format("2006-01-02")
		comp = &c
	}
	var out []ContabPendencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerPendencias(ctx, tx, comp, q.Status, uuid.Nil)
		return err
	})
	return out, err
}

func lerPendencias(ctx context.Context, tx pgx.Tx, comp *string, status string, id uuid.UUID) ([]ContabPendencia, error) {
	rows, err := tx.Query(ctx, `SELECT id, to_char(competencia, 'YYYY-MM'), tipo, referencia, titulo, bloqueia, status, criada_por_tipo, criada_por_nome, resolvida_em, resolvida_por, created_at
		FROM contab_pendencias WHERE ($1::date IS NULL OR competencia = $1::date) AND ($3::uuid IS NULL OR id = $3)
		AND ($2 = '' OR ($2 = 'abertas' AND status <> 'resolvida') OR status = $2) ORDER BY (status = 'resolvida'), created_at DESC LIMIT 200`, comp, status, nuloID(id))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContabPendencia, error) {
		var p ContabPendencia
		err := r.Scan(&p.ID, &p.Competencia, &p.Tipo, &p.Referencia, &p.Titulo, &p.Bloqueia, &p.Status, &p.CriadaPor, &p.CriadaPorNome, &p.ResolvidaEm, &p.ResolvidaPor, &p.CriadoEm)
		p.Mensagens, p.Anexos = []ContabPendMsg{}, []ContabAnexo{}
		return p, err
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ContabPendencia{}
	}
	for i := range out {
		mr, err := tx.Query(ctx, `SELECT id, autor_tipo, autor_nome, texto, created_at FROM contab_pendencia_msgs WHERE pendencia_id = $1 ORDER BY created_at, id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Mensagens, err = pgx.CollectRows(mr, func(r pgx.CollectableRow) (ContabPendMsg, error) {
			var m ContabPendMsg
			return m, r.Scan(&m.ID, &m.AutorTipo, &m.AutorNome, &m.Texto, &m.CriadoEm)
		})
		if err != nil {
			return nil, err
		}
		if out[i].Mensagens == nil {
			out[i].Mensagens = []ContabPendMsg{}
		}
		ar, err := tx.Query(ctx, `SELECT id, nome, tamanho, created_at FROM anexos WHERE entidade = $1 AND entidade_id = $2 ORDER BY created_at, id`, cadastros.EntidadePendenciaContador, out[i].ID)
		if err != nil {
			return nil, err
		}
		if out[i].Anexos, err = pgx.CollectRows(ar, pgx.RowToStructByPos[ContabAnexo]); err != nil {
			return nil, err
		}
		if out[i].Anexos == nil {
			out[i].Anexos = []ContabAnexo{}
		}
	}
	return out, nil
}

func nuloID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// avisoPendencia manda o e-mail ao outro lado (melhor esforço: a pendência já está gravada).
func (s *Service) avisarPendencia(ctx context.Context, id uuid.UUID, lado, empresa string, titulo, mensagem string, contadorEmail string, empresaEmails []string) {
	if _, ok := s.avisosPend.Permitir(id.String()); !ok {
		return // muitas mensagens na mesma hora: a conversa continua no sistema, só o e-mail para
	}
	assunto := "Pendência da contabilidade - " + texto.UmaLinha(empresa) + ": " + texto.UmaLinha(titulo)
	corpo := mensagem + "\n\nAcesse o Nitrous para responder."
	var destinos []string
	if lado == "contador" {
		destinos = empresaEmails
	} else if contadorEmail != "" {
		destinos = []string{contadorEmail}
	}
	for _, d := range destinos {
		if err := s.mail.Enviar(ctx, pmail.Msg{Para: d, Assunto: assunto, Corpo: corpo}); err != nil {
			slog.ErrorContext(ctx, "contabilidade: aviso de pendência", "err", err)
		}
	}
}

// tocarSino põe no sino da empresa o que o contador fez (o que a própria empresa faz não toca o dela). O e-mail da pendência já
// sai por avisarPendencia, então aqui é só o sino. fato identifica o acontecimento: o mesmo não avisa duas vezes.
func tocarSino(ctx context.Context, tx pgx.Tx, lado string, fato uuid.UUID, titulo, texto string) error {
	if lado != "contador" {
		return nil
	}
	_, err := notificacoes.AvisarEmpresaTx(ctx, tx, notificacoes.NovoAviso{EventoID: fato, Tipo: notificacoes.PendenciaContador,
		Titulo: "Pendência do contador: " + titulo, Texto: texto, Link: "/configuracoes/contabilidade", SoSino: true})
	return err
}

// destinosDoAviso lê, na empresa, quem recebe o aviso do outro lado.
func destinosDoAviso(ctx context.Context, tx pgx.Tx) (empresa, emailContador string, usuarios []string, err error) {
	var tenant uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id, nome FROM tenants WHERE id = app_tenant()`).Scan(&tenant, &empresa); err != nil {
		return
	}
	// Sem vínculo conectado o e-mail do contador fica vazio, como antes; erro de banco volta (ROB-51).
	if _, err = db.Opcional(tx.QueryRow(ctx, `SELECT v.email_convidado FROM contab_vinculos v WHERE v.status = 'conectado'`), &emailContador); err != nil {
		return
	}
	usuarios, err = emailsDaContabilidade(ctx, tx, tenant)
	return
}

// emailsDaContabilidade devolve o e-mail de quem tem hoje «config.contabilidade»: vale o curinga e valem as camadas e negações.
func emailsDaContabilidade(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]string, error) {
	const perm = "config.contabilidade"
	ids, err := acesso.CandidatosComPermissao(ctx, tx, tenant, perm)
	if err != nil {
		return nil, err
	}
	pessoas, err := acesso.PrincipaisDasPessoas(ctx, tx, tenant, ids)
	if err != nil {
		return nil, err
	}
	ids = ids[:0]
	for _, p := range pessoas {
		if p.Can(perm) {
			ids = append(ids, p.UserID)
		}
	}
	rows, err := tx.Query(ctx, `SELECT email FROM users WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Service) CriarPendencia(ctx context.Context, in ContabPendenciaInput) (ContabPendencia, error) {
	lado, err := s.ladoPendencia(ctx, true)
	if err != nil {
		return ContabPendencia{}, err
	}
	mes, err := s.mesDe(in.Competencia)
	if err != nil {
		return ContabPendencia{}, err
	}
	titulo := strings.TrimSpace(in.Titulo)
	if len([]rune(titulo)) < 3 {
		return ContabPendencia{}, apperr.Invalid(map[string]string{"titulo": "Descreva a pendência."})
	}
	// O MCP não aplica os limites do Huma: o service confere o tamanho para os dois caminhos.
	if len([]rune(titulo)) > 120 || len([]rune(in.Mensagem)) > 2000 {
		return ContabPendencia{}, apperr.Invalid(map[string]string{"mensagem": "Texto longo demais (título até 120, mensagem até 2000 caracteres)."})
	}
	p := authctx.Atual(ctx)
	var out ContabPendencia
	var empresa, emailContador string
	var usuarios []string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO contab_pendencias (id, tenant_id, competencia, tipo, referencia, titulo, bloqueia, criada_por_tipo, criada_por_nome)
			VALUES ($1, app_tenant(), $2::date, $3, $4, $5, $6, $7, $8)`, id, mes.Format("2006-01-02"), in.Tipo, strings.TrimSpace(in.Referencia), titulo, in.Bloqueia, lado, p.Nome); err != nil {
			return err
		}
		if m := strings.TrimSpace(in.Mensagem); m != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO contab_pendencia_msgs (id, tenant_id, pendencia_id, autor_tipo, autor_nome, texto) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
				uuid.Must(uuid.NewV7()), id, lado, p.Nome, m); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "contab_pendencia", id, "pendencia_criada", map[string]any{"competencia": in.Competencia, "bloqueia": in.Bloqueia, "por": lado}); err != nil {
			return err
		}
		if err := atualizarResumo(ctx, tx, mes); err != nil {
			return err
		}
		l, err := lerPendencias(ctx, tx, nil, "", id)
		if err != nil || len(l) == 0 {
			return err
		}
		out = l[0]
		if err := tocarSino(ctx, tx, lado, id, titulo, p.Nome+" abriu uma pendência de "+mes.Format("01/2006")+"."); err != nil {
			return err
		}
		empresa, emailContador, usuarios, err = destinosDoAviso(ctx, tx)
		return err
	})
	if err == nil {
		s.avisarPendencia(ctx, out.ID, lado, empresa, titulo, fmt.Sprintf("%s abriu uma pendência de %s.\n\n%s", p.Nome, mes.Format("01/2006"), strings.TrimSpace(in.Mensagem)), emailContador, usuarios)
	}
	return out, err
}

// Responder acrescenta uma mensagem. A resposta da empresa deixa a pendência «respondida»; a do contador a reabre («aberta»).
func (s *Service) ResponderPendencia(ctx context.Context, id uuid.UUID, in ContabMsgInput) (ContabPendencia, error) {
	lado, err := s.ladoPendencia(ctx, true)
	if err != nil {
		return ContabPendencia{}, err
	}
	texto := strings.TrimSpace(in.Texto)
	if texto == "" {
		return ContabPendencia{}, apperr.Invalid(map[string]string{"texto": "Informe a mensagem."})
	}
	if len([]rune(texto)) > 2000 {
		return ContabPendencia{}, apperr.Invalid(map[string]string{"texto": "A mensagem pode ter até 2000 caracteres."})
	}
	p := authctx.Atual(ctx)
	var out ContabPendencia
	var empresa, emailContador string
	var usuarios []string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status, titulo string
		var comp time.Time
		err := tx.QueryRow(ctx, `SELECT status, titulo, competencia FROM contab_pendencias WHERE id = $1 FOR UPDATE`, id).Scan(&status, &titulo, &comp)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pendência")
		}
		if err != nil {
			return err
		}
		if status == "resolvida" {
			return apperr.Conflict("Esta pendência já foi resolvida.")
		}
		novo := "aberta"
		if lado == "empresa" {
			novo = "respondida"
		}
		msg := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO contab_pendencia_msgs (id, tenant_id, pendencia_id, autor_tipo, autor_nome, texto) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
			msg, id, lado, p.Nome, texto); err != nil {
			return err
		}
		if err := tocarSino(ctx, tx, lado, msg, titulo, p.Nome+" respondeu."); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contab_pendencias SET status = $2, updated_at = now() WHERE id = $1`, id, novo); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_pendencia", id, "pendencia_respondida", map[string]any{"por": lado}); err != nil {
			return err
		}
		l, err := lerPendencias(ctx, tx, nil, "", id)
		if err != nil || len(l) == 0 {
			return err
		}
		out = l[0]
		empresa, emailContador, usuarios, err = destinosDoAviso(ctx, tx)
		out.Titulo = titulo
		return err
	})
	if err == nil {
		s.avisarPendencia(ctx, id, lado, empresa, out.Titulo, p.Nome+" respondeu:\n\n"+texto, emailContador, usuarios)
	}
	return out, err
}

// ResolverPendencia dá baixa. Numa pendência impeditiva só quem a abriu (em regra, o contador) pode dar a baixa; a empresa responde. Libera o SPED e o fechamento se era a última impeditiva.
func (s *Service) ResolverPendencia(ctx context.Context, id uuid.UUID) (ContabPendencia, error) {
	lado, err := s.ladoPendencia(ctx, true)
	if err != nil {
		return ContabPendencia{}, err
	}
	p := authctx.Atual(ctx)
	var out ContabPendencia
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var comp time.Time
		// pendência que impede o SPED e o fechamento: a baixa é de quem a abriu; a empresa só responde (continua impedindo)
		var bloqueia bool
		var criadaPor string
		if err := tx.QueryRow(ctx, `SELECT bloqueia, criada_por_tipo FROM contab_pendencias WHERE id = $1 AND status <> 'resolvida' FOR UPDATE`, id).Scan(&bloqueia, &criadaPor); err == nil {
			if bloqueia && lado != criadaPor {
				return apperr.Forbidden("Só quem abriu a pendência pode dar baixa nela enquanto ela impede o SPED e o fechamento. Responda e aguarde o contador.")
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err := tx.QueryRow(ctx, `UPDATE contab_pendencias SET status = 'resolvida', resolvida_em = now(), resolvida_por = $2, updated_at = now() WHERE id = $1 AND status <> 'resolvida' RETURNING competencia`,
			id, p.Nome+" ("+lado+")").Scan(&comp)
		if errors.Is(err, pgx.ErrNoRows) {
			var existe bool
			// EXISTS sempre devolve uma linha; erro de banco volta em vez de virar «não encontrada» (ROB-51).
			if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contab_pendencias WHERE id = $1)`, id), &existe); err != nil {
				return err
			}
			if existe {
				return apperr.Conflict("Esta pendência já foi resolvida.")
			}
			return apperr.NotFound("Pendência")
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_pendencia", id, "pendencia_resolvida", map[string]any{"por": lado}); err != nil {
			return err
		}
		if err := atualizarResumo(ctx, tx, br.InicioMes(comp)); err != nil {
			return err
		}
		l, err := lerPendencias(ctx, tx, nil, "", id)
		if err != nil || len(l) == 0 {
			return err
		}
		out = l[0]
		return tocarSino(ctx, tx, lado, uuid.NewSHA1(id, []byte("resolvida")), out.Titulo, p.Nome+" deu baixa na pendência.")
	})
	return out, err
}
