package entradaxml

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Teto dos anexos de uma mensagem: o Worker repassa o que o Cloudflare entrega (até 25 MiB por e-mail).
const (
	MaxAnexos       = 20
	MaxBytesAnexos  = 40 << 20
	maxMsgDetalhe   = 200
	maxAssunto      = 200
	maxDetalhesJSON = 100
)

// ErrNaoEncontrado é a resposta única para código inexistente, errado ou girado: nada diferencia um do outro.
var ErrNaoEncontrado = apperr.NotFound("Endereço")

type Anexo struct {
	Nome     string
	Conteudo []byte
}

// Entrada é o e-mail já separado pelo Worker.
type Entrada struct {
	Para       string // o destinatário do e-mail: xml-<código>@<domínio>
	De         string
	Assunto    string
	MensagemID string // Message-ID do e-mail (ou sha256 do corpo, se vier vazio); o mesmo e-mail reenviado pelo Worker não vale duas vezes
	DMARC      string // resultado do DMARC lido pelo Worker em Authentication-Results: pass, fail, none…; «fail» nunca importa direto
	Anexos     []Anexo
}

// Tetos do que espera conferência, por endereço: o anexo fica no banco até alguém decidir ou até a rotina descartar.
const (
	MaxPendentes      = 50
	MaxBytesPendentes = 200 << 20
	DiasPendente      = 14
)

// codigoDe extrai o código de «xml-<código>@domínio»; vazio se o endereço não tem o formato.
func codigoDe(para string) string {
	local, _, ok := strings.Cut(enderecoPuro(para), "@")
	codigo, tem := strings.CutPrefix(local, "xml-")
	if !ok || !tem || len(codigo) != 16 {
		return ""
	}
	return codigo
}

type enderecoResolvido struct {
	ID, Tenant, Loja uuid.UUID
}

// resolver acha a empresa pelo código, como nitrous_sys (ainda não há sessão). Inexistente, inativo e girado dão o mesmo erro.
func (s *Service) resolver(ctx context.Context, codigo string) (enderecoResolvido, error) {
	var r enderecoResolvido
	if codigo == "" {
		return r, ErrNaoEncontrado
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, tenant_id, loja_id FROM entrada_xml_enderecos WHERE codigo = $1 AND ativo`, codigo).Scan(&r.ID, &r.Tenant, &r.Loja)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isNotFound(err) {
			return r, ErrNaoEncontrado
		}
		return r, err
	}
	return r, nil
}

func sistema(r enderecoResolvido) authctx.Principal {
	return authctx.Principal{TenantID: r.Tenant, LojaID: r.Loja, Nome: "Entrada de XML por e-mail", Tipo: "sistema", Canal: "email", TodasLojas: true, Perms: []string{permImportar}}
}

// Receber trata um e-mail. Remetente confiável (ou lista vazia): importa agora. Fora da lista: guarda os anexos e espera confirmação.
func (s *Service) Receber(ctx context.Context, e Entrada) (EntradaXMLMensagem, error) {
	codigo := codigoDe(e.Para)
	if codigo == "" {
		return EntradaXMLMensagem{}, ErrNaoEncontrado
	}
	end, err := s.resolver(ctx, codigo)
	if err != nil {
		return EntradaXMLMensagem{}, err
	}
	// só códigos que existem entram no contador: quem inventa códigos não enche a memória (o limite por IP já o segura)
	if retry, ok := s.porCodigo.Permitir(codigo); !ok {
		return EntradaXMLMensagem{}, apperr.TooManyRequests("Muitos e-mails em pouco tempo para este endereço. Tente novamente mais tarde.", retry)
	}
	ctx = authctx.With(ctx, sistema(end))

	var lista []string
	var existente *EntradaXMLMensagem
	e.MensagemID = texto.LimitarBytes(strings.TrimSpace(e.MensagemID), 300)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT remetentes_confiaveis FROM entrada_xml_enderecos WHERE id = $1`, end.ID).Scan(&lista); err != nil {
			return err
		}
		if e.MensagemID == "" {
			return nil
		}
		m, err := lerMensagem(ctx, tx, `WHERE endereco_id = $1 AND mensagem_id = $2`, end.ID, e.MensagemID)
		if err == nil {
			existente = &m
		} else if !errors.Is(err, pgx.ErrNoRows) && !isNotFound(err) {
			return err
		}
		return nil
	})
	if err != nil {
		return EntradaXMLMensagem{}, err
	}
	if existente != nil { // o Worker reenviou o mesmo e-mail: nada muda
		return *existente, nil
	}

	m := EntradaXMLMensagem{ID: uuid.Must(uuid.NewV7()), RemetenteMascarado: MascararRemetente(e.De), Assunto: texto.LimitarAparando(e.Assunto, maxAssunto), Arquivos: len(e.Anexos), Detalhes: []EntradaXMLDetalhe{}}
	// Importa direto só quem está numa lista preenchida, sem falha de DMARC e com toda NF-e autorizada (protocolo válido). O remetente
	// do e-mail não prova nada: sem essas três condições a mensagem inteira espera conferência.
	if !remetenteConfiavel(lista, e.De) || strings.EqualFold(strings.TrimSpace(e.DMARC), "fail") || !todasProtocoladas(e.Anexos) {
		m.Estado = "aguardando_confirmacao"
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var n int
			var bytes int64
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT m.id), coalesce(sum(length(a.conteudo)), 0) FROM entrada_xml_mensagens m LEFT JOIN entrada_xml_anexos a ON a.mensagem_id = m.id
				WHERE m.endereco_id = $1 AND m.estado = 'aguardando_confirmacao'`, end.ID).Scan(&n, &bytes); err != nil {
				return err
			}
			novo := int64(0)
			for _, a := range e.Anexos {
				novo += int64(len(a.Conteudo))
			}
			if n >= s.maxPendentes || bytes+novo > s.maxBytes {
				return apperr.TooManyRequests("Há e-mails demais aguardando conferência neste endereço. Confirme ou descarte os pendentes em Notas de compras.", time.Hour)
			}
			if ok, err := gravarMensagem(ctx, tx, end, &m, e.MensagemID); err != nil || !ok {
				return err
			}
			for _, a := range e.Anexos {
				if _, err := tx.Exec(ctx, `INSERT INTO entrada_xml_anexos (id, tenant_id, mensagem_id, nome, conteudo) VALUES ($1, app_tenant(), $2, $3, $4)`,
					uuid.Must(uuid.NewV7()), m.ID, texto.LimitarAparando(a.Nome, 200), a.Conteudo); err != nil {
					return err
				}
			}
			return publicar(ctx, tx, end.Loja, m)
		})
		return m, err
	}

	s.processar(ctx, anexosDe(e.Anexos), &m)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ok, err := gravarMensagem(ctx, tx, end, &m, e.MensagemID)
		if err != nil || !ok {
			return err
		}
		return publicar(ctx, tx, end.Loja, m)
	})
	return m, err
}

// todasProtocoladas: toda NF-e dos anexos (abrindo os .zip) tem protocolo válido. NFS-e e o resto não têm protocolo para conferir aqui;
// um e-mail só com isso importa direto pela lista de remetentes (e a assinatura do XML vira selo no histórico da nota).
func todasProtocoladas(anexos []Anexo) bool {
	xmls, _, _ := expandir(anexosDe(anexos))
	for _, a := range xmls {
		raiz, err := raizXML(a.Conteudo)
		if err == nil && (raiz == "nfeProc" || raiz == "NFe") && !notas.ProtocoloValido(a.Conteudo) {
			return false
		}
	}
	return true
}

func isNotFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindNotFound
}

func anexosDe(in []Anexo) []notas.ArquivoXML {
	out := make([]notas.ArquivoXML, 0, len(in))
	for _, a := range in {
		out = append(out, notas.ArquivoXML{Nome: a.Nome, Conteudo: a.Conteudo})
	}
	return out
}

// gravarMensagem grava o histórico. false: já existia uma mensagem com o mesmo Message-ID (corrida entre dois reenvios).
func gravarMensagem(ctx context.Context, tx pgx.Tx, end enderecoResolvido, m *EntradaXMLMensagem, msgID string) (bool, error) {
	det, _ := json.Marshal(m.Detalhes)
	var mid any
	if msgID != "" {
		mid = msgID
	}
	err := tx.QueryRow(ctx, `INSERT INTO entrada_xml_mensagens (id, tenant_id, endereco_id, loja_id, mensagem_id, remetente_mascarado, assunto, estado, arquivos, importadas, duplicadas, erros, nao_suportados, detalhes)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (tenant_id, endereco_id, mensagem_id) WHERE mensagem_id IS NOT NULL DO NOTHING RETURNING recebida_em`,
		m.ID, end.ID, end.Loja, mid, m.RemetenteMascarado, m.Assunto, m.Estado, m.Arquivos, m.Importadas, m.Duplicadas, m.Erros, m.NaoSuportados, det).Scan(&m.RecebidaEm)
	if errors.Is(err, pgx.ErrNoRows) {
		gravada, err := lerMensagem(ctx, tx, `WHERE endereco_id = $1 AND mensagem_id = $2`, end.ID, mid)
		if err == nil {
			*m = gravada
		}
		return false, err
	}
	if err != nil {
		return false, err
	}
	return true, audit.Log(ctx, tx, "entrada_xml", m.ID, "recebida", map[string]any{"estado": m.Estado, "arquivos": m.Arquivos, "importadas": m.Importadas, "erros": m.Erros})
}

// publicar manda o resultado ao sino (consumidor «sino» do despachante de eventos).
func publicar(ctx context.Context, tx pgx.Tx, loja uuid.UUID, m EntradaXMLMensagem) error {
	return eventos.PublicarNaLoja(ctx, tx, eventos.EntradaXMLRecebida, m.ID, &loja, map[string]any{
		"id": m.ID, "estado": m.Estado, "remetente": m.RemetenteMascarado, "arquivos": m.Arquivos, "importadas": m.Importadas,
		"duplicadas": m.Duplicadas, "erros": m.Erros, "nao_suportados": m.NaoSuportados, "loja_id": loja,
	})
}

// ---------- Processamento ----------

// raizXML devolve o nome do elemento raiz sem interpretar o documento (o decodificador do Go não expande entidades e DTD é recusado).
func raizXML(b []byte) (string, error) {
	d := xml.NewDecoder(bytes.NewReader(texto.SemBOMBytes(b)))
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF {
				return "", errors.New("vazio")
			}
			return "", err
		}
		switch t := tok.(type) {
		case xml.Directive:
			return "", errors.New("DTD não é aceito")
		case xml.StartElement:
			return t.Name.Local, nil
		}
	}
}

func eXMLOuZip(a notas.ArquivoXML) bool {
	n := strings.ToLower(a.Nome)
	return strings.HasSuffix(n, ".xml") || strings.HasSuffix(n, ".zip") || bytes.HasPrefix(a.Conteudo, []byte("PK\x03\x04"))
}

// expandir separa o que é XML ou .zip e abre os .zip. processar e todasProtocoladas usam a mesma: o que for importado é exatamente o que
// foi conferido (os tetos de recusados do ExpandirArquivos contam o que entra nele).
func expandir(anexos []notas.ArquivoXML) (xmls []notas.ArquivoXML, falhas []notasservico.ImportacaoNFSeArquivo, ignorados []string) {
	var candidatos []notas.ArquivoXML
	for _, a := range anexos {
		if eXMLOuZip(a) {
			candidatos = append(candidatos, a)
		} else {
			ignorados = append(ignorados, a.Nome)
		}
	}
	xmls, falhas = notasservico.ExpandirArquivos(candidatos)
	return xmls, falhas, ignorados
}

// processar abre os .zip (limites e caminhos do ExpandirArquivos), separa por tipo de documento e passa cada grupo pelo importador da
// tela de Notas de compras. Preenche os contadores e o estado de m. Nunca devolve erro: o que falhar vira linha do histórico.
func (s *Service) processar(ctx context.Context, anexos []notas.ArquivoXML, m *EntradaXMLMensagem) {
	m.Detalhes = []EntradaXMLDetalhe{}
	add := func(d EntradaXMLDetalhe) {
		d.Arquivo, d.Mensagem = texto.LimitarAparando(d.Arquivo, 120), texto.LimitarAparando(d.Mensagem, maxMsgDetalhe)
		switch d.Status {
		case "importada":
			m.Importadas++
		case "duplicada":
			m.Duplicadas++
		case "nao_suportado":
			m.NaoSuportados++
		case "erro":
			m.Erros++
		}
		if len(m.Detalhes) < maxDetalhesJSON {
			m.Detalhes = append(m.Detalhes, d)
		}
	}
	total := 0
	for _, a := range anexos {
		total += len(a.Conteudo)
	}
	entram := anexos
	if len(anexos) > MaxAnexos || total > MaxBytesAnexos {
		add(EntradaXMLDetalhe{Arquivo: "(anexos)", Status: "erro", Tipo: "outro", Mensagem: "Anexos demais ou grandes demais para um e-mail."})
		entram = nil
	}
	xmls, falhas, ignorados := expandir(entram)
	for _, nome := range ignorados {
		add(EntradaXMLDetalhe{Arquivo: nome, Status: "ignorado", Tipo: "outro", Mensagem: "Anexo que não é XML nem .zip, ignorado."})
	}
	for _, f := range falhas {
		add(EntradaXMLDetalhe{Arquivo: f.Arquivo, Status: "erro", Tipo: "outro", Mensagem: f.Mensagem})
	}
	var nfes, servicos []notas.ArquivoXML
	for _, a := range xmls {
		raiz, err := raizXML(a.Conteudo)
		switch {
		case err != nil:
			add(EntradaXMLDetalhe{Arquivo: a.Nome, Status: "erro", Tipo: "outro", Mensagem: "Este arquivo não é um XML válido."})
		case raiz == "nfeProc" || raiz == "NFe":
			nfes = append(nfes, a)
		case raiz == "cteProc" || raiz == "CTe" || raiz == "cteOSProc" || raiz == "CTeOS":
			add(EntradaXMLDetalhe{Arquivo: a.Nome, Status: "nao_suportado", Tipo: "cte", Mensagem: "A importação de CT-e ainda não está disponível neste canal."})
		case strings.HasPrefix(raiz, "proc") || strings.HasPrefix(raiz, "res") || strings.HasPrefix(raiz, "evento"):
			add(EntradaXMLDetalhe{Arquivo: a.Nome, Status: "ignorado", Tipo: "outro", Mensagem: "O arquivo é um evento ou resumo, não uma nota fiscal."})
		default:
			servicos = append(servicos, a)
		}
	}
	for i := 0; i < len(nfes); i += notas.MaxArquivosXML {
		fim := min(i+notas.MaxArquivosXML, len(nfes))
		res, err := s.notas.ImportarNotasCompras(ctx, nfes[i:fim])
		if err != nil {
			for _, a := range nfes[i:fim] {
				add(EntradaXMLDetalhe{Arquivo: a.Nome, Status: "erro", Tipo: "nfe", Mensagem: mensagemDe(err)})
			}
			continue
		}
		for _, d := range res.Detalhes {
			add(EntradaXMLDetalhe{Arquivo: d.Arquivo, Status: statusDe(d.Status), Tipo: "nfe", Mensagem: d.Mensagem})
		}
	}
	for i := 0; i < len(servicos); i += notasservico.MaxArquivosEnvioNFSe {
		fim := min(i+notasservico.MaxArquivosEnvioNFSe, len(servicos))
		res, err := s.nfse.ImportarXMLNFSe(ctx, servicos[i:fim], notasservico.SentidoTomada, notasservico.ImportacaoNFSeOpcoes{})
		if err != nil {
			for _, a := range servicos[i:fim] {
				add(EntradaXMLDetalhe{Arquivo: a.Nome, Status: "erro", Tipo: "nfse", Mensagem: mensagemDe(err)})
			}
			continue
		}
		for _, d := range res.Detalhes {
			add(EntradaXMLDetalhe{Arquivo: d.Arquivo, Status: statusDe(d.Status), Tipo: "nfse", Mensagem: d.Mensagem})
		}
	}
	switch {
	case m.Importadas+m.Duplicadas == 0:
		m.Estado = "erro"
		if len(m.Detalhes) == 0 {
			m.Detalhes = append(m.Detalhes, EntradaXMLDetalhe{Arquivo: "(e-mail)", Status: "erro", Tipo: "outro", Mensagem: "O e-mail não contém nenhum XML."})
			m.Erros++
		}
	case m.Erros+m.NaoSuportados > 0:
		m.Estado = "parcial"
	default:
		m.Estado = "importada"
	}
}

func statusDe(s string) string {
	switch s {
	case "importada", "cadastros":
		return "importada"
	case "duplicada":
		return "duplicada"
	}
	return "erro"
}

func mensagemDe(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Msg
	}
	return "Não foi possível importar este arquivo."
}

// ---------- Histórico e confirmação ----------

type leitor interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const colunasMensagem = `id, recebida_em, remetente_mascarado, assunto, estado, arquivos, importadas, duplicadas, erros, nao_suportados, detalhes`

func lerMensagem(ctx context.Context, q leitor, onde string, args ...any) (EntradaXMLMensagem, error) {
	var m EntradaXMLMensagem
	var det []byte
	// x:ok sql: colunasMensagem é constante e onde é literal passado pelos chamadores deste arquivo; valores em $n
	err := q.QueryRow(ctx, `SELECT `+colunasMensagem+` FROM entrada_xml_mensagens `+onde, args...).Scan(&m.ID, &m.RecebidaEm, &m.RemetenteMascarado, &m.Assunto, &m.Estado, &m.Arquivos, &m.Importadas, &m.Duplicadas, &m.Erros, &m.NaoSuportados, &det)
	if err != nil {
		return m, err
	}
	if json.Unmarshal(det, &m.Detalhes) != nil || m.Detalhes == nil {
		m.Detalhes = []EntradaXMLDetalhe{}
	}
	return m, nil
}

// Listar devolve o histórico, do mais recente.
func (s *Service) Listar(ctx context.Context, page, perPage int) (EntradaXMLPagina, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return EntradaXMLPagina{}, err
	}
	j := db.NovaJanela(page, perPage, 20, 100)
	out := EntradaXMLPagina{Items: []EntradaXMLMensagem{}, Page: j.Page, PerPage: j.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx) // quem só alcança algumas lojas não vê o que chegou nas outras
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM entrada_xml_mensagens WHERE NOT $1 OR loja_id = ANY($2)`, restrito, lojas).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: colunasMensagem é constante e j.SQL() só leva inteiros
		rows, err := tx.Query(ctx, `SELECT `+colunasMensagem+` FROM entrada_xml_mensagens WHERE NOT $1 OR loja_id = ANY($2) ORDER BY recebida_em DESC, id DESC`+j.SQL(), restrito, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m EntradaXMLMensagem
			var det []byte
			if err := rows.Scan(&m.ID, &m.RecebidaEm, &m.RemetenteMascarado, &m.Assunto, &m.Estado, &m.Arquivos, &m.Importadas, &m.Duplicadas, &m.Erros, &m.NaoSuportados, &det); err != nil {
				return err
			}
			if json.Unmarshal(det, &m.Detalhes) != nil || m.Detalhes == nil {
				m.Detalhes = []EntradaXMLDetalhe{}
			}
			out.Items = append(out.Items, m)
		}
		return rows.Err()
	})
	return out, err
}

// Confirmar importa os anexos de uma mensagem que esperava confirmação.
func (s *Service) Confirmar(ctx context.Context, id uuid.UUID) (EntradaXMLMensagem, error) {
	if err := perms.Require(ctx, permImportar); err != nil {
		return EntradaXMLMensagem{}, err
	}
	p, err := quem(ctx)
	if err != nil {
		return EntradaXMLMensagem{}, err
	}
	var loja uuid.UUID
	var anexos []notas.ArquivoXML
	m := EntradaXMLMensagem{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var estado string
		if err := tx.QueryRow(ctx, `SELECT estado, loja_id FROM entrada_xml_mensagens WHERE id = $1 FOR UPDATE`, id).Scan(&estado, &loja); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if estado != "aguardando_confirmacao" {
			return apperr.Conflict("Esta mensagem já foi tratada.")
		}
		var err error
		if m, err = lerMensagem(ctx, tx, `WHERE id = $1`, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT nome, conteudo FROM entrada_xml_anexos WHERE mensagem_id = $1 ORDER BY nome, id`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a notas.ArquivoXML
			if err := rows.Scan(&a.Nome, &a.Conteudo); err != nil {
				return err
			}
			anexos = append(anexos, a)
		}
		return rows.Err()
	})
	if err != nil {
		return EntradaXMLMensagem{}, err
	}
	pl := p
	pl.LojaID = loja
	pl.TodasLojas = true
	s.processar(authctx.With(ctx, pl), anexos, &m)
	det, _ := json.Marshal(m.Detalhes)
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "entrada_xml", id, "confirmada", map[string]any{"estado": m.Estado, "importadas": m.Importadas, "erros": m.Erros})
			}
		}()
		tag, err := tx.Exec(ctx, `UPDATE entrada_xml_mensagens SET estado = $2, importadas = $3, duplicadas = $4, erros = $5, nao_suportados = $6, detalhes = $7, decidida_por = $8, decidida_em = now()
			WHERE id = $1 AND estado = 'aguardando_confirmacao'`, id, m.Estado, m.Importadas, m.Duplicadas, m.Erros, m.NaoSuportados, det, num.UUIDOuNil(p.AtorID()))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM entrada_xml_anexos WHERE mensagem_id = $1`, id); err != nil {
			return err
		}
		return publicar(ctx, tx, loja, m)
	})
	return m, err
}

// Descartar joga fora uma mensagem que esperava confirmação, sem importar nada.
func (s *Service) Descartar(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, permImportar); err != nil {
		return err
	}
	p, err := quem(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "entrada_xml", id, "descartada", nil)
			}
		}()
		var loja uuid.UUID
		err = tx.QueryRow(ctx, `UPDATE entrada_xml_mensagens SET estado = 'descartada', decidida_por = $2, decidida_em = now() WHERE id = $1 AND estado = 'aguardando_confirmacao' RETURNING loja_id`,
			id, num.UUIDOuNil(p.AtorID())).Scan(&loja)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Esta mensagem não está aguardando confirmação.")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil { // recusado desfaz a transação
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM entrada_xml_anexos WHERE mensagem_id = $1`, id)
		return err
	})
}
