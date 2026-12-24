package mensageria

import (
	"context"
	"encoding/json"
	"log/slog"

	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

// CH: caixa de conversas. As mensagens que os clientes mandam chegam pelo webhook da Evolution e vão para a conversa do contato,
// DENTRO da empresa dona da instância (o nome da instância é gerado pelo servidor e único no sistema). As respostas passam pela
// mesma fila de saída (finalidade «resposta»: sem opt-in, só dentro de 24 h da última mensagem do contato, nunca para quem saiu).

// Permissões da caixa de conversas.
const (
	PermConversasVer       = "conversas.ver"
	PermConversasResponder = "conversas.responder"
)

const maxTextoEntrada = 4000

// maxIdadeEntrada: reenvio atrasado da Evolution não vira conversa nova nem reabre a janela de 24 h.
const maxIdadeEntrada = 24 * time.Hour

// atualizacaoEvolution é o evento de recibo (MESSAGES_UPDATE): o estado de uma mensagem que enviamos.
type atualizacaoEvolution struct {
	KeyID  string         `json:"keyId"`
	Key    whatsapp.Chave `json:"key"`
	Status string         `json:"status"`
}

// Entrada de webhook, já filtrada (contato individual do Brasil, sem grupo, status, mensagem nossa nem velha).
type recebida struct {
	Contato  string // 55 + DDD + número, só dígitos
	ID       string
	Nome     string
	Texto    string
	Tipo     string // texto ou outro
	Instante time.Time
	// L5: o arquivo que veio junto (vazio = nada a guardar)
	Categoria   string // imagem, audio ou documento
	Ref         string // como o provedor o baixa (BaixadorDeMidia)
	NomeArquivo string // dado de quem mandou: nunca vira caminho
}

type recibo struct {
	ID     string
	Status Status
}

// ExtrairEntrada lê o corpo do webhook (formato de platform/whatsapp): devolve a instância, as mensagens recebidas e os recibos.
func ExtrairEntrada(corpo []byte, agora time.Time) (instancia string, msgs []recebida, recibos []recibo) {
	ev, ok := whatsapp.LerEvento(corpo)
	if !ok {
		return "", nil, nil
	}
	for _, m := range ev.Mensagens() {
		t, ok := m.Instante()
		if ok && agora.Sub(t) > maxIdadeEntrada {
			continue
		}
		if !ok {
			t = agora
		}
		numero, ok := m.Key.Telefone()
		if !ok {
			continue
		}
		texto, tipo := m.Texto(), "texto"
		if texto == "" {
			tipo = "outro"
			switch {
			case m.Message.ImageMessage != nil:
				texto = "[imagem]"
			case m.Message.AudioMessage != nil:
				texto = "[áudio]"
			case m.Message.VideoMessage != nil:
				texto = "[vídeo]"
			case m.Documento() != nil:
				texto = "[documento]"
			case m.Message.StickerMessage != nil:
				texto = "[figurinha]"
			default:
				texto = "[mensagem sem texto]"
			}
		}
		if utf8.RuneCountInString(texto) > maxTextoEntrada {
			texto = string([]rune(texto)[:maxTextoEntrada])
		}
		nome := strings.TrimSpace(m.PushName)
		if utf8.RuneCountInString(nome) > 80 {
			nome = string([]rune(nome)[:80])
		}
		msg := recebida{Contato: strings.TrimPrefix(numero, "+"), ID: m.Key.ID, Nome: nome, Texto: texto, Tipo: tipo, Instante: t}
		if msg.Categoria, msg.NomeArquivo = m.Arquivo(); msg.Categoria != "" {
			msg.Ref = m.Key.ID
		}
		msgs = append(msgs, msg)
	}
	if ev.Nome == "messages.update" {
		for _, raw := range ev.Itens() {
			var u atualizacaoEvolution
			if json.Unmarshal(raw, &u) != nil {
				continue
			}
			id := u.KeyID
			if id == "" {
				id = u.Key.ID
			}
			if id == "" || len(id) > 200 { // o recibo só casa com o que NÓS enviamos (id_externo da fila)
				continue
			}
			switch strings.ToUpper(u.Status) {
			case "DELIVERY_ACK", "DELIVERED":
				recibos = append(recibos, recibo{id, StatusEntregue})
			case "READ", "PLAYED":
				recibos = append(recibos, recibo{id, StatusLida})
			case "ERROR", "FAILED":
				recibos = append(recibos, recibo{id, StatusFalhou})
			}
		}
	}
	return ev.Instancia, msgs, recibos
}

func (s *Service) contextoDe(ctx context.Context, tenant uuid.UUID) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, Tipo: "sistema", Nome: "WhatsApp", Canal: "sistema"})
}

// WebhookEmpresas é o dono das instâncias das empresas na rota única do webhook (platform/whatsapp/receptor). Sem a assinatura da instância,
// a chamada é recusada quando a instância é de alguma empresa; instância de ninguém é ignorada.
func (s *Service) WebhookEmpresas(ctx context.Context, instancia string, assinado bool, corpo []byte) (recusar bool) {
	if !assinado {
		var existe bool
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM msg_canais WHERE instancia = $1)`, instancia).Scan(&existe)
		}); err != nil {
			slog.Warn("mensageria: webhook", "err", Mascarar(err.Error()))
			return true
		}
		return existe
	}
	if err := s.Receber(ctx, corpo); err != nil {
		slog.Warn("mensageria: webhook", "err", Mascarar(err.Error()))
	}
	return false
}

// Receber trata o corpo de um webhook da Evolution: acha a empresa pela instância (como nitrous_sys, só id e empresa do canal),
// grava as mensagens na conversa do contato e registra os recibos. Instância desconhecida ou canal desligado: ignora, sem erro.
func (s *Service) Receber(ctx context.Context, corpo []byte) error {
	inst, msgs, recibos := ExtrairEntrada(corpo, s.agora())
	if inst == "" || (len(msgs) == 0 && len(recibos) == 0) {
		return nil
	}
	var tenant uuid.UUID
	var canalID uuid.UUID
	var ativo bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT tenant_id, id, ativo FROM msg_canais WHERE instancia = $1`, inst).Scan(&tenant, &canalID, &ativo)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	})
	if err != nil || tenant == uuid.Nil || !ativo {
		return err
	}
	s.tratarEntrada(s.contextoDe(ctx, tenant), canalID, msgs, recibos)
	return nil
}

// tratarEntrada grava as mensagens que o cliente mandou na conversa e registra os recibos de envio. É o mesmo caminho para todo provedor de
// WhatsApp (Evolution e Meta): o ctx já leva a empresa dona do canal.
func (s *Service) tratarEntrada(ctx context.Context, canalID uuid.UUID, msgs []recebida, recibos []recibo) {
	for _, m := range msgs {
		nova, err := s.guardarEntrada(ctx, canalID, m)
		if err != nil {
			slog.Warn("mensageria: não gravei a mensagem recebida", "err", Mascarar(err.Error()))
			continue
		}
		if nova != nil && m.Categoria != "" && s.Arquivos != nil {
			s.baixarDepois(ctx, nova.MsgID)
		}
		// CH-IA: avisa quem quiser tratar a mensagem nova (a resposta automática). O gancho não pode atrasar nem derrubar o webhook.
		if nova != nil && s.AoReceber != nil {
			s.AoReceber(ctx, *nova)
		}
	}
	for _, r := range recibos {
		if err := s.RegistrarStatus(ctx, r.ID, r.Status); err != nil {
			if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.KindNotFound {
				slog.Warn("mensageria: não registrei o recibo", "err", Mascarar(err.Error()))
			}
		}
	}
}

// EntradaNova descreve uma mensagem de cliente recém-gravada na conversa (CH-IA: o gancho AoReceber a recebe).
type EntradaNova struct {
	Tenant     uuid.UUID
	CanalID    uuid.UUID
	ConversaID uuid.UUID
	MsgID      uuid.UUID
	Contato    string
	Tipo       string // texto ou outro (imagem, áudio…)
	Saiu       bool   // a mensagem foi um pedido de saída (SAIR, PARAR…): quem a trata não responde
}

func (s *Service) guardarEntrada(ctx context.Context, canalID uuid.UUID, m recebida) (*EntradaNova, error) {
	var nova *EntradaNova
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nova = nil
		var pessoa *uuid.UUID
		var nomeCadastro string
		pessoa, nomeCadastro = pessoaPorTelefone(ctx, tx, m.Contato)
		nome := nomeCadastro
		if nome == "" {
			nome = m.Nome
		}
		cid, novaConversa, err := garantirConversa(ctx, tx, canalID, m.Contato, nome, pessoa)
		if err != nil {
			return err
		}
		mid := uuid.Must(uuid.NewV7())
		midia := ""
		if m.Categoria != "" && s.Arquivos != nil {
			midia = MidiaBaixando
		}
		var ref, categoria, nomeArquivo string
		if midia != "" {
			ref, categoria, nomeArquivo = texto.Limitar(m.Ref, refMidiaMax), m.Categoria, texto.Limitar(m.NomeArquivo, texto.NomeArquivoMax)
		}
		n, err := tx.Exec(ctx, `INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, id_externo, criado_em, midia_estado, midia_ref, midia_categoria, midia_nome)
			VALUES ($1, app_tenant(), $2, 'entrada', $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`, mid, cid, m.Tipo, m.Texto, m.ID, m.Instante, midia, ref, categoria, nomeArquivo)
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			return nil // reenvio do webhook: já está na conversa
		}
		if _, err := tx.Exec(ctx, `UPDATE msg_conversas SET previa = left($2, 120), nao_lidas = nao_lidas + 1, ultima_entrada_em = greatest(coalesce(ultima_entrada_em, $3), $3),
			ultima_em = greatest(ultima_em, $3), arquivada = false WHERE id = $1`, cid, m.Texto, m.Instante); err != nil {
			return err
		}
		// Opt-out: «SAIR», «PARAR»… revoga o consentimento do contato (origem resposta_do_contato); o que está na fila para ele é bloqueado no envio.
		saiu := false
		if m.Tipo == "texto" && pedeSair(m.Texto) {
			saiu = true
			if _, err := gravarConsentimento(ctx, tx, CanalWhatsApp, m.Contato, ConsentimentoRevogado, "resposta_do_contato", pessoa, "pediu para sair"); err != nil {
				return err
			}
		}
		// CRM-G10: número desconhecido que escreve pela primeira vez (e não pediu para sair) pode virar lead
		if novaConversa && pessoa == nil && !saiu && m.Tipo != "" && s.AoContatoNovo != nil {
			s.contatoNovo(ctx, tx, ContatoNovo{CanalID: canalID, ConversaID: cid, Contato: m.Contato, Nome: m.Nome})
		}
		if p, ok := authctx.From(ctx); ok {
			nova = &EntradaNova{Tenant: p.TenantID, CanalID: canalID, ConversaID: cid, MsgID: mid, Contato: m.Contato, Tipo: m.Tipo, Saiu: saiu}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return nova, nil
}

// pessoaPorTelefone acha o cliente pelo celular ou telefone. Casa pelos 8 últimos dígitos (ignora o nono dígito) e pelo DDD quando o
// cadastro o tem: o mesmo final em outro DDD é outra pessoa.
func pessoaPorTelefone(ctx context.Context, tx pgx.Tx, contato string) (*uuid.UUID, string) {
	p := clientesPorTelefone(ctx, tx, contato, false)
	if len(p) == 0 {
		return nil, ""
	}
	return &p[0].ID, p[0].Nome
}

// unicoClientePorTelefone é o cliente ativo com o telefone, só quando há exatamente um: com dois, quem decide é a pessoa.
func unicoClientePorTelefone(ctx context.Context, tx pgx.Tx, contato string) *uuid.UUID {
	p := clientesPorTelefone(ctx, tx, contato, true)
	if len(p) != 1 {
		return nil
	}
	return &p[0].ID
}

type clienteDoTelefone struct {
	ID   uuid.UUID
	Nome string
}

// clientesPorTelefone devolve até dois clientes com o telefone (os ativos e mais recentes primeiro).
func clientesPorTelefone(ctx context.Context, tx pgx.Tx, contato string, soAtivos bool) []clienteDoTelefone {
	if len(contato) < 8 {
		return nil
	}
	fim, ddd := contato[len(contato)-8:], ""
	if len(contato) >= 12 && strings.HasPrefix(contato, "55") {
		ddd = contato[2:4]
	}
	// sem o 55 do país (só quando sobram DDD e número), para o DDD ficar nos dois primeiros dígitos
	rows, err := tx.Query(ctx, `SELECT p.id, p.nome FROM pessoas p, LATERAL (SELECT regexp_replace(regexp_replace(coalesce(n, ''), '\D', '', 'g'), '^55(\d{10,11})$', '\1') AS d
		FROM unnest(ARRAY[p.celular, p.telefone]) AS n) f
		WHERE p.deleted_at IS NULL AND p.papel = 'cliente' AND right(f.d, 8) = $1 AND (length(f.d) < 10 OR $2 = '' OR left(f.d, 2) = $2)
		AND (p.ativo OR NOT $3::boolean)
		GROUP BY p.id -- o mesmo número nos dois campos é uma pessoa só
		ORDER BY p.ativo DESC, p.updated_at DESC LIMIT 2`, fim, ddd, soAtivos)
	if err != nil {
		return nil
	}
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[clienteDoTelefone])
	if err != nil {
		return nil
	}
	return lista
}

// garantirConversa acha ou cria a conversa do contato; `nova` diz que esta chamada a criou (xmax = 0: a linha não é um UPDATE).
func garantirConversa(ctx context.Context, tx pgx.Tx, canalID uuid.UUID, contato, nome string, pessoa *uuid.UUID) (id uuid.UUID, nova bool, err error) {
	err = tx.QueryRow(ctx, `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome, pessoa_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5)
		ON CONFLICT (tenant_id, canal_id, contato) DO UPDATE SET
			nome = CASE WHEN msg_conversas.nome = '' THEN EXCLUDED.nome ELSE msg_conversas.nome END,
			pessoa_id = coalesce(msg_conversas.pessoa_id, EXCLUDED.pessoa_id)
		RETURNING id, (xmax = 0)`, uuid.Must(uuid.NewV7()), canalID, contato, nome, pessoa).Scan(&id, &nova)
	return id, nova, err
}

// ContatoNovo descreve o número que escreveu pela primeira vez e não é cliente (CRM-G10: vira lead, se a empresa ligou isso).
type ContatoNovo struct {
	CanalID    uuid.UUID
	ConversaID uuid.UUID
	Contato    string // só dígitos, com o 55
	Nome       string // o nome que o WhatsApp mostra (pode vir vazio)
}

// contatoNovo chama o gancho dentro de um ponto de salvamento: falha ao criar o lead nunca derruba a mensagem do cliente.
func (s *Service) contatoNovo(ctx context.Context, tx pgx.Tx, c ContatoNovo) {
	var erroLead error
	err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
		erroLead = s.AoContatoNovo(ctx, sp, c)
		return erroLead
	})
	if erroLead != nil {
		slog.Warn("mensageria: não criei o lead do contato novo", "err", Mascarar(erroLead.Error()))
	} else if falha, ok := err.(*db.ErroSavepoint); ok && falha.Etapa == "liberar" {
		slog.Warn("mensageria: não salvei o lead do contato novo", "err", Mascarar(err.Error()))
	}
}

// espelharSaida põe a mensagem enviada por nós (pedido, cobrança, resposta…) na conversa do contato, para a caixa mostrar o fio inteiro.
func espelharSaida(ctx context.Context, tx pgx.Tx, canalID uuid.UUID, destino string, e Entrada, outbox uuid.UUID, autor string) error {
	pessoa := e.PessoaID
	nome := e.Nome
	if pessoa == nil {
		var n string
		pessoa, n = pessoaPorTelefone(ctx, tx, destino)
		if nome == "" {
			nome = n
		}
	}
	cid, _, err := garantirConversa(ctx, tx, canalID, destino, nome, pessoa)
	if err != nil {
		return err
	}
	texto, tipo := e.Texto, e.Tipo
	if tipo != TipoTexto && texto == "" {
		texto = e.ArquivoNome
	}
	if _, err := tx.Exec(ctx, `INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, outbox_id, autor_nome)
		VALUES ($1, app_tenant(), $2, 'saida', $3, $4, $5, $6)`, uuid.Must(uuid.NewV7()), cid, tipo, texto, outbox, autor); err != nil {
		return err
	}
	previa := texto
	if tipo != TipoTexto && e.ArquivoNome != "" {
		previa = "[documento] " + e.ArquivoNome
	}
	_, err = tx.Exec(ctx, `UPDATE msg_conversas SET previa = left($2, 120), ultima_em = now() WHERE id = $1`, cid, previa)
	return err
}

// ---------- Leitura e resposta (HTTP e MCP) ----------

type ConversaContato struct {
	ID              uuid.UUID  `json:"id"`
	Canal           string     `json:"canal" enum:"whatsapp,telegram"`
	WhatsAppOficial bool       `json:"whatsapp_oficial,omitempty" doc:"O canal da conversa usa o WhatsApp oficial (Meta): permite enviar modelo aprovado mesmo fora da janela de 24 h"`
	IAEstado        string     `json:"ia_estado" enum:"auto,precisa_atendente,humano" doc:"CH-IA: auto = a IA pode responder; precisa_atendente = esperando uma pessoa; humano = uma pessoa assumiu"`
	IAMotivo        string     `json:"ia_motivo" doc:"Código do motivo do encaminhamento (vazio quando não há)"`
	Contato         string     `json:"contato" doc:"Telefone só com dígitos (55 + DDD + número)"`
	Nome            string     `json:"nome"`
	PessoaID        *uuid.UUID `json:"pessoa_id" doc:"Cliente do cadastro com este telefone, quando existe"`
	Previa          string     `json:"previa"`
	NaoLidas        int        `json:"nao_lidas"`
	UltimaEm        time.Time  `json:"ultima_em"`
	JanelaAte       *time.Time `json:"janela_ate" doc:"Até quando dá para responder sem consentimento (24 h depois da última mensagem do contato); vazio = fechada"`
	Arquivada       bool       `json:"arquivada"`
	Consentimento   string     `json:"consentimento" enum:"concedido,revogado,nenhum" doc:"Estado do opt-in do contato para mensagens ativas (cobrança, pedidos)"`
}

type MensagemContato struct {
	ID       uuid.UUID `json:"id"`
	Direcao  string    `json:"direcao" enum:"entrada,saida"`
	Tipo     string    `json:"tipo" enum:"texto,documento,imagem,outro"`
	Texto    string    `json:"texto"`
	Estado   string    `json:"estado" doc:"Só nas mensagens de saída: estado na fila (pendente, enviada, entregue, lida, morta, bloqueada…)"`
	Erro     string    `json:"erro"`
	Autor    string    `json:"autor"`
	CriadoEm time.Time `json:"criado_em"`
	// Arquivo que o cliente mandou nesta mensagem (L5); ausente quando não há.
	Arquivo *ArquivoMensagem `json:"arquivo,omitempty" required:"false"`
}

type PaginaConversasContato struct {
	Items    []ConversaContato `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PerPage  int               `json:"per_page"`
	NaoLidas int               `json:"nao_lidas" doc:"Conversas com mensagem por ler (na caixa inteira, sem o filtro de busca)"`
}

// DecisaoIA é o que a IA decidiu diante de uma mensagem do cliente (CH-IA). Guarda só códigos e contagens, nunca o texto do cliente.
type DecisaoIA struct {
	ID          uuid.UUID `json:"id"`
	Decisao     string    `json:"decisao" enum:"processando,respondeu,encaminhou,ignorou"`
	Motivo      string    `json:"motivo" doc:"Código: pediu_humano, reclamacao, negociacao, pagamento, nao_sei, outro, limite, teto, anexo, fora_do_horario, desligada, saiu, erro_ia…"`
	Ferramentas []string  `json:"ferramentas" doc:"Consultas que a IA fez (buscar_produtos, meus_pedidos…)"`
	CustoMicro  int64     `json:"custo_microusd"`
	CriadoEm    time.Time `json:"criado_em"`
}

type ConversaContatoDetalhe struct {
	ConversaContato
	Mensagens  []MensagemContato `json:"mensagens" doc:"Da mais antiga para a mais nova (as últimas 200)"`
	DecisoesIA []DecisaoIA       `json:"decisoes_ia" doc:"Decisões da IA nesta conversa, da mais antiga para a mais nova (as últimas 100)"`
}

type FiltroConversas struct {
	Busca     string
	NaoLidas  bool
	Arquivada bool
	Precisa   bool // só as conversas que esperam uma pessoa (CH-IA)
	Page      int
	PerPage   int
}

const colunasConversa = `c.id, c.canal_tipo, c.canal_oficial, c.contato, c.nome, c.pessoa_id, c.previa, c.nao_lidas, c.ultima_em,
	CASE WHEN c.ultima_entrada_em > now() - interval '24 hours' THEN c.ultima_entrada_em + interval '24 hours' END, c.arquivada,
	coalesce((SELECT k.situacao FROM msg_consentimentos k WHERE k.canal_tipo = c.canal_tipo AND k.contato = c.contato ORDER BY k.registrado_em DESC, k.id DESC LIMIT 1), 'nenhum'),
	CASE WHEN c.ia_estado = 'humano' AND c.ia_estado_em < now() - interval '12 hours' THEN 'auto' ELSE c.ia_estado END, c.ia_motivo`

const fromConversa = ` FROM (SELECT cv.*, ca.tipo AS canal_tipo, (ca.ativo AND ca.provedor = 'meta_cloud') AS canal_oficial FROM msg_conversas cv JOIN msg_canais ca ON ca.id = cv.canal_id) c`

func (s *Service) lerConversa(r pgx.Row) (ConversaContato, error) {
	var c ConversaContato
	err := r.Scan(&c.ID, &c.Canal, &c.WhatsAppOficial, &c.Contato, &c.Nome, &c.PessoaID, &c.Previa, &c.NaoLidas, &c.UltimaEm, &c.JanelaAte, &c.Arquivada, &c.Consentimento, &c.IAEstado, &c.IAMotivo)
	c.WhatsAppOficial = c.WhatsAppOficial && s.oficialLigado()
	return c, err
}

// Conversas lista a caixa, da mais recente para a mais antiga.
func (s *Service) Conversas(ctx context.Context, f FiltroConversas) (PaginaConversasContato, error) {
	if err := perms.Require(ctx, PermConversasVer); err != nil {
		return PaginaConversasContato{}, err
	}
	j := db.NovaJanela(f.Page, f.PerPage, 30, 100)
	out := PaginaConversasContato{Items: []ConversaContato{}, Page: j.Page, PerPage: j.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM msg_conversas WHERE nao_lidas > 0 AND NOT arquivada`).Scan(&out.NaoLidas); err != nil {
			return err
		}
		c := db.NovasCondicoes()
		c.Add("c.arquivada = ?", f.Arquivada)
		if f.NaoLidas {
			c.Raw("c.nao_lidas > 0")
		}
		if f.Precisa {
			c.Raw("c.ia_estado = 'precisa_atendente'")
		}
		if b := strings.TrimSpace(f.Busca); b != "" {
			fone := "" // padrão vazio não casa com contato nenhum
			if d := br.Digits(b); d != "" {
				fone = db.Contem(d)
			}
			c.AddArgs("(app_norm(c.nome) LIKE ?1 OR c.contato LIKE ?2)", db.Contem(busca.Norm(b)), fone)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+fromConversa+` `+c.Clausula(), c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasConversa+fromConversa+` `+c.Clausula()+` ORDER BY c.ultima_em DESC, c.id DESC`+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ConversaContato, error) { return s.lerConversa(r) })
		return err
	})
	return out, err
}

// Conversa devolve uma conversa com as últimas 200 mensagens. Não marca como lida (use MarcarLida).
func (s *Service) Conversa(ctx context.Context, id uuid.UUID) (ConversaContatoDetalhe, error) {
	if err := perms.Require(ctx, PermConversasVer); err != nil {
		return ConversaContatoDetalhe{}, err
	}
	var out ConversaContatoDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := s.lerConversa(tx.QueryRow(ctx, `SELECT `+colunasConversa+fromConversa+` WHERE c.id = $1`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Conversa")
		}
		if err != nil {
			return err
		}
		out.ConversaContato = c
		// «baixando» há mais de 10 min é download que morreu (o servidor reiniciou): aparece como falha
		rows, err := tx.Query(ctx, `SELECT * FROM (SELECT m.id, m.direcao, m.tipo, m.texto, coalesce(o.estado, ''), coalesce(o.erro, ''), m.autor_nome, m.criado_em,
			m.midia_estado,
			coalesce(a.nome, ''), coalesce(a.mime, ''), coalesce(a.tamanho, 0)
			FROM msg_conversa_msgs m LEFT JOIN msg_outbox o ON o.id = m.outbox_id LEFT JOIN anexos a ON a.entidade = $2 AND a.entidade_id = m.id
			WHERE m.conversa_id = $1 ORDER BY m.criado_em DESC, m.id DESC LIMIT 200) x ORDER BY criado_em, id`, id, EntidadeMidia)
		if err != nil {
			return err
		}
		out.Mensagens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MensagemContato, error) {
			var m MensagemContato
			var a ArquivoMensagem
			err := r.Scan(&m.ID, &m.Direcao, &m.Tipo, &m.Texto, &m.Estado, &m.Erro, &m.Autor, &m.CriadoEm, &a.Estado, &a.Nome, &a.Mime, &a.Tamanho)
			if a.Estado != "" {
				if a.Estado == MidiaGuardada {
					a.Leitura = arquivo.LeituraDePedido(a.Mime, a.Tamanho)
				}
				m.Arquivo = &a
			}
			return m, err
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT * FROM (SELECT id, decisao, motivo, ferramentas, custo_microusd, criado_em FROM msg_ia_decisoes WHERE conversa_id = $1
			ORDER BY criado_em DESC, id DESC LIMIT 100) x ORDER BY criado_em, id`, id)
		if err != nil {
			return err
		}
		out.DecisoesIA, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DecisaoIA, error) {
			var d DecisaoIA
			return d, r.Scan(&d.ID, &d.Decisao, &d.Motivo, &d.Ferramentas, &d.CustoMicro, &d.CriadoEm)
		})
		return err
	})
	return out, err
}

// MarcarLida zera o contador de não lidas (ou o devolve, com lida=false).
func (s *Service) MarcarLida(ctx context.Context, id uuid.UUID, lida bool) error {
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := tx.Exec(ctx, `UPDATE msg_conversas SET nao_lidas = CASE WHEN $2 THEN 0 ELSE greatest(nao_lidas, 1) END WHERE id = $1`, id, lida)
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			return apperr.NotFound("Conversa")
		}
		return nil
	})
}

// Arquivar tira a conversa da caixa (uma mensagem nova do contato a traz de volta).
func (s *Service) Arquivar(ctx context.Context, id uuid.UUID, arquivar bool) error {
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := tx.Exec(ctx, `UPDATE msg_conversas SET arquivada = $2 WHERE id = $1`, id, arquivar)
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			return apperr.NotFound("Conversa")
		}
		return audit.Log(ctx, tx, "conversa_mensagem", id, map[bool]string{true: "arquivada", false: "reaberta"}[arquivar], nil)
	})
}

// Responder enfileira a resposta ao contato (finalidade «resposta»). A chave opcional deixa o clique duplo inofensivo.
func (s *Service) Responder(ctx context.Context, id uuid.UUID, texto, chave string) (MensagemFila, error) {
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return MensagemFila{}, err
	}
	texto = strings.TrimSpace(texto)
	if texto == "" || utf8.RuneCountInString(texto) > 1500 {
		return MensagemFila{}, apperr.InvalidMsg("Escreva a mensagem (até 1.500 caracteres).")
	}
	var contato string
	var pessoa *uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT contato, pessoa_id FROM msg_conversas WHERE id = $1`, id).Scan(&contato, &pessoa)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Conversa")
		}
		return err
	})
	if err != nil {
		return MensagemFila{}, err
	}
	if chave = strings.TrimSpace(chave); chave == "" {
		chave = uuid.Must(uuid.NewV7()).String()
	}
	oid := id
	out, err := s.Enfileirar(ctx, Entrada{Canal: CanalWhatsApp, Finalidade: FinalidadeResposta, Tipo: TipoTexto, Destino: contato, Texto: texto,
		Chave: "resposta:" + id.String() + ":" + chave, Origem: "conversa", OrigemID: &oid, PessoaID: pessoa})
	if err == nil {
		// CH-IA: uma pessoa respondeu, então a IA se cala nesta conversa (por 12 h, ou até devolverem a conversa a ela).
		_ = s.db.TxRegistrando(ctx, "mensageria: silenciar a IA depois da resposta humana", func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE msg_conversas SET ia_estado = 'humano', ia_motivo = '', ia_estado_em = now() WHERE id = $1`, id)
			return e
		})
	}
	return out, err
}

// SimularEntrada faz de conta que o contato escreveu para o número da empresa (dev, testes e E2E; a rota só existe fora de produção).
// Passa pelo mesmo caminho do webhook (instância → empresa), então prova o roteamento de ponta a ponta sem a Evolution.
func (s *Service) SimularEntrada(ctx context.Context, contato, texto string) error {
	return s.simular(ctx, contato, "sim-"+uuid.Must(uuid.NewV7()).String(), map[string]any{"conversation": texto})
}

// SimularArquivo faz de conta que o contato mandou um arquivo: guarda os bytes no provedor falso, que o download vai buscar.
func (s *Service) SimularArquivo(ctx context.Context, contato, categoria, nome string, dados []byte) error {
	falso, ok := s.provedor(ProvedorFake).(*Fake)
	if !ok {
		return apperr.Conflict("O provedor de teste não está ligado.")
	}
	id := "sim-" + uuid.Must(uuid.NewV7()).String()
	falso.ReceberMidia(id, dados)
	campo := map[string]string{"imagem": "imageMessage", "audio": "audioMessage", "documento": "documentMessage"}[categoria]
	return s.simular(ctx, contato, id, map[string]any{campo: map[string]any{"fileName": nome}})
}

func (s *Service) simular(ctx context.Context, contato, id string, mensagem map[string]any) error {
	c, err := NormalizarContato(CanalWhatsApp, contato)
	if err != nil {
		return apperr.InvalidMsg(err.Error())
	}
	var inst string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ca, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if err != nil {
			return err
		}
		if ca == nil || ca.instancia == "" {
			return apperr.Conflict("Configure o canal de WhatsApp primeiro.")
		}
		inst = ca.instancia
		return nil
	})
	if err != nil {
		return err
	}
	corpo, _ := json.Marshal(map[string]any{"event": "messages.upsert", "instance": inst, "data": map[string]any{
		"key": map[string]any{"remoteJid": c + "@s.whatsapp.net", "fromMe": false, "id": id}, "pushName": "Cliente de teste",
		"message": mensagem, "messageTimestamp": s.agora().Unix()}})
	return s.Receber(ctx, corpo)
}

// ContatoSaiu diz se o contato pediu para sair (SAIR, PARAR…): quem automatiza respostas não escreve para ele.
func (s *Service) ContatoSaiu(ctx context.Context, canal, contato string) (bool, error) {
	var rev bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { rev, e = consentimentoRevogado(ctx, tx, canal, contato); return })
	return rev, err
}
