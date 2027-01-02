package correio

// O que o dono faz com o e-mail da empresa no console (CD-35, 73B). Toda operação confere o dono (quem não é recebe 404); as que
// mudam alguma coisa gravam a auditoria na mesma transação. Texto de e-mail é dado de terceiro: sai daqui como texto puro.

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// Caixas que não são um endereço.
const (
	CaixaEnviados    = "enviados"
	CaixaArquivados  = "arquivados"
	CaixaDescartados = "descartados"
)

const (
	dmarcAprovado = "pass"
	telaCorreio   = "E-mail da empresa"
	maxChamado    = 4000
)

// ComConsole liga o lado do dono: a conferência e a auditoria do console, o envio pela plataforma e a chave de envio.
func (s *Service) ComConsole(p *plataforma.Service, m mail.Sender, envio bool) *Service {
	s.console, s.mail, s.envio = p, m, envio
	return s
}

// EnvioLigado diz se o console pode responder e escrever.
func (s *Service) EnvioLigado() bool { return s.envio && s.mail != nil && s.mail.Ativo() }

func (s *Service) dono(ctx context.Context) (plataforma.Dono, error) {
	if s.console == nil {
		return plataforma.Dono{}, apperr.NotFound("Recurso")
	}
	return s.console.Dono(ctx)
}

// acaoDono roda fn e a auditoria na mesma transação.
func (s *Service) acaoDono(ctx context.Context, fn func(tx pgx.Tx) (plataforma.Acao, error)) error {
	d, err := s.dono(ctx)
	if err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		a, err := fn(tx)
		if err != nil || a.Nome == "" { // nada mudou: nada a registrar
			return err
		}
		return s.console.AuditarTx(ctx, tx, d, a)
	})
}

type CorreioEnderecoConsole struct {
	CorreioEndereco
	Assinatura string `json:"assinatura"`
}

type CorreioConfiguracao struct {
	RecebimentoConfigurado bool                     `json:"recebimento_configurado"`
	EnvioLigado            bool                     `json:"envio_ligado"`
	Enderecos              []CorreioEnderecoConsole `json:"enderecos"`
	NaoLidas               map[string]int           `json:"nao_lidas" doc:"Conversas não lidas por caixa"`
	OcupadoBytes           int64                    `json:"ocupado_bytes"`
	TetoBytes              int64                    `json:"teto_bytes"`
}

// Configuracao é o estado da tela: o que está ligado, os endereços, o contador de não lidas e o espaço usado.
func (s *Service) Configuracao(ctx context.Context) (CorreioConfiguracao, error) {
	out := CorreioConfiguracao{RecebimentoConfigurado: s.Ativo(), EnvioLigado: s.EnvioLigado(), Enderecos: []CorreioEnderecoConsole{}}
	if _, err := s.dono(ctx); err != nil {
		return out, err
	}
	enderecos, err := s.Enderecos(ctx)
	if err != nil {
		return out, err
	}
	assinaturas := map[uuid.UUID]string{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, assinatura FROM plataforma_correio_enderecos`)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var a string
		_, err = pgx.ForEachRow(rows, []any{&id, &a}, func() error { assinaturas[id] = a; return nil })
		return err
	})
	if err != nil {
		return out, err
	}
	for _, e := range enderecos {
		out.Enderecos = append(out.Enderecos, CorreioEnderecoConsole{e, assinaturas[e.ID]})
	}
	if out.NaoLidas, err = s.NaoLidas(ctx); err != nil {
		return out, err
	}
	out.OcupadoBytes, out.TetoBytes, err = s.Ocupacao(ctx)
	return out, err
}

// Lista devolve as conversas de uma caixa: um endereço (parte local ou «outros»), «enviados», «arquivados» ou «descartados».
func (s *Service) Lista(ctx context.Context, caixa, q string, page, perPage int) (CorreioPagina, error) {
	if _, err := s.dono(ctx); err != nil {
		return CorreioPagina{}, err
	}
	f := Filtro{Q: q, Page: page, PerPage: perPage}
	switch caixa {
	case CaixaEnviados:
		f.Enviadas = true
	case CaixaArquivados:
		f.Estado = Arquivada
	case CaixaDescartados:
		f.Estado = Descartada
	default:
		f.Caixa, f.SemArquivadas = caixa, true
	}
	return s.Conversas(ctx, f)
}

type CorreioMensagemConsole struct {
	CorreioMensagem
	RemetenteConfirmado bool       `json:"remetente_confirmado" doc:"Só com DMARC «pass»"`
	ResponderPara       string     `json:"responder_para" doc:"Destinatário sugerido; vazio quando o remetente não foi confirmado"`
	ReplyToDifere       bool       `json:"reply_to_difere"`
	AgendadaPara        *time.Time `json:"agendada_para,omitempty"`
	EnviadaEm           *time.Time `json:"enviada_em,omitempty"`
	ErroEnvio           string     `json:"erro_envio" enum:",bloqueio_provedor,nao_enviado,incerto"`
}

type CorreioConversaConsole struct {
	Conversa CorreioConversa          `json:"conversa"`
	Itens    []CorreioMensagemConsole `json:"itens" doc:"Da mais antiga para a mais nova"`
}

// respostaPara é o destinatário sugerido para responder a uma mensagem: o nosso destinatário, se a mensagem é nossa; o remetente, só
// quando o DMARC o confirmou. Quem entra numa conversa sem passar no DMARC nunca vira destinatário por padrão.
func respostaPara(sentido, de, para, dmarc string) string {
	if sentido == SentidoSaida {
		return para
	}
	if dmarc == dmarcAprovado {
		return de
	}
	return ""
}

// Detalhe abre uma conversa (a leitura vai para a auditoria). Não muda o estado: a tela chama MarcarLida.
func (s *Service) Detalhe(ctx context.Context, id uuid.UUID) (CorreioConversaConsole, error) {
	out := CorreioConversaConsole{Itens: []CorreioMensagemConsole{}}
	d, err := s.dono(ctx)
	if err != nil {
		return out, err
	}
	c, err := s.Conversa(ctx, id)
	if err != nil {
		return out, err
	}
	out.Conversa = c.Conversa
	posicao := map[uuid.UUID]int{}
	for i, m := range c.Itens {
		posicao[m.ID] = i
		out.Itens = append(out.Itens, CorreioMensagemConsole{CorreioMensagem: m, RemetenteConfirmado: m.Sentido == SentidoEntrada && m.DMARC == dmarcAprovado,
			ResponderPara: respostaPara(m.Sentido, m.De, m.Para, m.DMARC),
			ReplyToDifere: m.Sentido == SentidoEntrada && m.ReplyTo != "" && !strings.Contains(texto.NormalizarEmail(m.ReplyTo), texto.NormalizarEmail(m.De))})
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, agendada_para, enviada_em, erro_envio FROM plataforma_correio_mensagens WHERE conversa_id = $1 AND sentido = $2`, id, SentidoSaida)
		if err != nil {
			return err
		}
		var m uuid.UUID
		var agendada, enviada *time.Time
		var erro string
		_, err = pgx.ForEachRow(rows, []any{&m, &agendada, &enviada, &erro}, func() error {
			if i, ok := posicao[m]; ok {
				out.Itens[i].AgendadaPara, out.Itens[i].EnviadaEm, out.Itens[i].ErroEnvio = agendada, enviada, erro
			}
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	s.console.AuditarLeitura(ctx, d, telaCorreio, map[string]any{"conversa": id})
	return out, nil
}

// MarcarLida tira a conversa das não lidas (a leitura já é auditada em Detalhe).
func (s *Service) MarcarLida(ctx context.Context, id uuid.UUID) error {
	if _, err := s.dono(ctx); err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_correio_conversas SET estado = $2, estado_em = $3 WHERE id = $1 AND estado = $4`, id, Aberta, s.relogio(), Nova)
		return err
	})
}

func acaoConversa(nome string, id uuid.UUID, motivo string) plataforma.Acao {
	return plataforma.Acao{Nome: nome, AlvoTipo: "correio_conversa", AlvoNome: id.String(), Motivo: motivo}
}

// Arquivar arquiva a conversa (cancelando o envio agendado); com desfazer, ela volta para a caixa.
func (s *Service) Arquivar(ctx context.Context, id uuid.UUID, desfazer bool) error {
	return s.mudarEstado(ctx, id, desfazer, Arquivada, "correio.arquivar", "correio.desarquivar")
}

// Descartar manda a conversa para «Descartados» (apagada após 30 dias) e cancela o envio agendado; com desfazer, ela volta.
func (s *Service) Descartar(ctx context.Context, id uuid.UUID, desfazer bool) error {
	return s.mudarEstado(ctx, id, desfazer, Descartada, "correio.descartar", "correio.restaurar")
}

func (s *Service) mudarEstado(ctx context.Context, id uuid.UUID, desfazer bool, estado, fazer, voltar string) error {
	nome := fazer
	if desfazer {
		estado, nome = Aberta, voltar
	}
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		a := acaoConversa(nome, id, "")
		if err := s.DefinirEstado(ctx, tx, id, estado); err != nil || desfazer {
			return a, err
		}
		// conversa guardada não envia depois: a tela avisa antes de confirmar
		t, err := tx.Exec(ctx, `UPDATE plataforma_correio_mensagens SET estado_envio = $2 WHERE conversa_id = $1 AND estado_envio = $3`, id, EnvioCancelada, EnvioAgendada)
		if err == nil && t.RowsAffected() > 0 {
			a.Dados = map[string]any{"envios_agendados_cancelados": t.RowsAffected()}
		}
		return a, err
	})
}

// ExcluirConversa apaga a conversa, as mensagens e os arquivos (pedido de titular); o motivo é obrigatório.
func (s *Service) ExcluirConversa(ctx context.Context, id uuid.UUID, motivo string) error {
	if _, err := s.dono(ctx); err != nil {
		return err
	}
	motivo, err := plataforma.MotivoObrigatorio(motivo)
	if err != nil {
		return err
	}
	var chaves []string
	err = s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		var err error
		chaves, err = s.Excluir(ctx, tx, id)
		return acaoConversa("correio.excluir", id, motivo), err
	})
	if err == nil {
		s.RemoverArquivos(ctx, chaves)
	}
	return err
}

// BloquearRemetente inclui o endereço ou «@domínio» na lista: as próximas mensagens dele não são guardadas.
func (s *Service) BloquearRemetente(ctx context.Context, remetente, motivo string) error {
	if _, err := s.dono(ctx); err != nil {
		return err
	}
	motivo, err := plataforma.MotivoObrigatorio(motivo)
	if err != nil {
		return err
	}
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		return plataforma.Acao{Nome: "correio.bloquear", AlvoTipo: "correio_bloqueio", AlvoNome: texto.NormalizarEmail(remetente), Motivo: motivo},
			s.Bloquear(ctx, tx, remetente, motivo)
	})
}

// ListarBloqueios é a lista de remetentes bloqueados.
func (s *Service) ListarBloqueios(ctx context.Context) ([]CorreioBloqueio, error) {
	if _, err := s.dono(ctx); err != nil {
		return nil, err
	}
	l, err := s.Bloqueios(ctx)
	if l == nil {
		l = []CorreioBloqueio{}
	}
	return l, err
}

// DesbloquearRemetente tira da lista.
func (s *Service) DesbloquearRemetente(ctx context.Context, id uuid.UUID) error {
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		return plataforma.Acao{Nome: "correio.desbloquear", AlvoTipo: "correio_bloqueio", AlvoNome: id.String()}, s.Desbloquear(ctx, tx, id)
	})
}

type CorreioEnderecoEntrada struct {
	Nome       string `json:"nome" minLength:"1" maxLength:"80"`
	Ativo      bool   `json:"ativo"`
	Assinatura string `json:"assinatura" maxLength:"2000"`
}

// AlterarEndereco muda o nome, a assinatura e se o endereço recebe na própria caixa (desativado, vai para «Outros endereços»).
func (s *Service) AlterarEndereco(ctx context.Context, id uuid.UUID, in CorreioEnderecoEntrada) error {
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		nome := texto.UmaLinha(in.Nome)
		if nome == "" {
			return plataforma.Acao{}, apperr.Invalid(apperr.Fields{"nome": "Informe o nome do endereço."})
		}
		var local string
		achou, err := db.Opcional(tx.QueryRow(ctx, `UPDATE plataforma_correio_enderecos SET nome = $2, ativo = $3, assinatura = $4 WHERE id = $1 RETURNING local`,
			id, nome, in.Ativo, strings.TrimSpace(in.Assinatura)), &local)
		if err == nil && !achou {
			err = apperr.NotFound("Endereço")
		}
		return plataforma.Acao{Nome: "correio.endereco", AlvoTipo: "correio_endereco", AlvoNome: local, Dados: map[string]any{"ativo": in.Ativo}}, err
	})
}

type CorreioModelo struct {
	ID      uuid.UUID `json:"id"`
	Nome    string    `json:"nome"`
	Assunto string    `json:"assunto"`
	Texto   string    `json:"texto"`
}

type CorreioModeloEntrada struct {
	Nome    string `json:"nome" minLength:"1" maxLength:"80"`
	Assunto string `json:"assunto" maxLength:"200"`
	Texto   string `json:"texto" minLength:"1" maxLength:"20000"`
}

// Modelos são os textos prontos para escrever e responder.
func (s *Service) Modelos(ctx context.Context) ([]CorreioModelo, error) {
	out := []CorreioModelo{}
	if _, err := s.dono(ctx); err != nil {
		return out, err
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, assunto, texto FROM plataforma_correio_modelos ORDER BY nome, id`)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CorreioModelo])
		out = append(out, l...)
		return err
	})
	return out, err
}

// SalvarModelo cria (id zero) ou altera um modelo.
func (s *Service) SalvarModelo(ctx context.Context, id uuid.UUID, in CorreioModeloEntrada) (CorreioModelo, error) {
	m := CorreioModelo{ID: id, Nome: texto.UmaLinha(in.Nome), Assunto: texto.UmaLinha(in.Assunto), Texto: strings.TrimSpace(in.Texto)}
	err := s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		a := plataforma.Acao{Nome: "correio.modelo", AlvoTipo: "correio_modelo", AlvoNome: m.Nome}
		f := apperr.Fields{}
		if m.Nome == "" {
			f.Add("nome", "Informe o nome do modelo.")
		}
		if m.Texto == "" {
			f.Add("texto", "Informe o texto do modelo.")
		}
		if err := f.Err(); err != nil {
			return a, err
		}
		if m.ID == uuid.Nil {
			m.ID = uuid.Must(uuid.NewV7())
			_, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_modelos (id, nome, assunto, texto, atualizado_em) VALUES ($1,$2,$3,$4,$5)`, m.ID, m.Nome, m.Assunto, m.Texto, s.relogio())
			return a, db.UnicaEmConflito(err, "Já existe um modelo com este nome.")
		}
		t, err := tx.Exec(ctx, `UPDATE plataforma_correio_modelos SET nome = $2, assunto = $3, texto = $4, atualizado_em = $5 WHERE id = $1`, m.ID, m.Nome, m.Assunto, m.Texto, s.relogio())
		if err == nil && t.RowsAffected() == 0 {
			return a, apperr.NotFound("Modelo")
		}
		return a, db.UnicaEmConflito(err, "Já existe um modelo com este nome.")
	})
	return m, err
}

// ExcluirModelo apaga um modelo.
func (s *Service) ExcluirModelo(ctx context.Context, id uuid.UUID) error {
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		var nome string
		achou, err := db.Opcional(tx.QueryRow(ctx, `DELETE FROM plataforma_correio_modelos WHERE id = $1 RETURNING nome`, id), &nome)
		if err == nil && !achou {
			err = apperr.NotFound("Modelo")
		}
		return plataforma.Acao{Nome: "correio.modelo_excluir", AlvoTipo: "correio_modelo", AlvoNome: nome}, err
	})
}

// ---------- abrir chamado a partir de um e-mail ----------

type CorreioEmpresaRemetente struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type CorreioChamadoPrevia struct {
	Disponivel bool                      `json:"disponivel"`
	Motivo     string                    `json:"motivo" doc:"Por que não é possível abrir o chamado"`
	Empresas   []CorreioEmpresaRemetente `json:"empresas"`
	Assunto    string                    `json:"assunto"`
	Texto      string                    `json:"texto" doc:"O que a empresa passará a ler"`
}

const naoIdentificado = "Remetente não identificado como usuário."

// previaChamado confere a mensagem escolhida: só o remetente confirmado pelo DMARC que é usuário ativo de uma empresa.
func previaChamado(ctx context.Context, tx pgx.Tx, conversa, mensagem uuid.UUID) (p CorreioChamadoPrevia, de string, chamado *uuid.UUID, err error) {
	p.Empresas = []CorreioEmpresaRemetente{}
	var sentido, dmarc, assunto, corpo string
	err = tx.QueryRow(ctx, `SELECT m.sentido, m.de, m.dmarc, m.assunto, m.texto, c.chamado_id FROM plataforma_correio_mensagens m
		JOIN plataforma_correio_conversas c ON c.id = m.conversa_id WHERE m.id = $1 AND c.id = $2 FOR UPDATE OF c`, mensagem, conversa).
		Scan(&sentido, &de, &dmarc, &assunto, &corpo, &chamado)
	if err != nil {
		return p, de, chamado, naoAchou(err, "Mensagem não encontrada.")
	}
	p.Assunto = texto.Reticencias(assunto, 80)
	if p.Assunto == "" {
		p.Assunto = "E-mail sem assunto"
	}
	p.Texto = texto.Limitar(strings.TrimSpace(corpo), maxChamado)
	switch {
	case chamado != nil:
		p.Motivo = "Esta conversa já tem um chamado aberto."
	case sentido != SentidoEntrada || dmarc != dmarcAprovado:
		p.Motivo = naoIdentificado
	case len([]rune(p.Texto)) < 3:
		p.Motivo = "A mensagem não tem texto para o chamado."
	default:
		rows, err := tx.Query(ctx, `SELECT empresa_id, empresa FROM app_console_correio_remetente($1)`, de)
		if err != nil {
			return p, de, chamado, err
		}
		if p.Empresas, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CorreioEmpresaRemetente]); err != nil {
			return p, de, chamado, err
		}
		if p.Disponivel = len(p.Empresas) > 0; !p.Disponivel {
			p.Motivo, p.Empresas = naoIdentificado, []CorreioEmpresaRemetente{}
		}
	}
	if !p.Disponivel {
		p.Texto = ""
	}
	return p, de, chamado, nil
}

// PreviaChamado é o que o dono vê antes de confirmar.
func (s *Service) PreviaChamado(ctx context.Context, conversa, mensagem uuid.UUID) (CorreioChamadoPrevia, error) {
	var p CorreioChamadoPrevia
	if _, err := s.dono(ctx); err != nil {
		return p, err
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		p, _, _, err = previaChamado(ctx, tx, conversa, mensagem)
		return err
	})
	return p, err
}

type CorreioChamadoEntrada struct {
	MensagemID uuid.UUID `json:"mensagem_id"`
	EmpresaID  uuid.UUID `json:"empresa_id"`
	Motivo     string    `json:"motivo" minLength:"10" maxLength:"300"`
}

type CorreioChamadoAberto struct {
	ChamadoID uuid.UUID `json:"chamado_id"`
	Numero    int64     `json:"numero"`
}

// AbrirChamado cria o chamado na empresa escolhida, em nome do usuário que escreveu. Repetir não abre outro. Anexos não vão.
func (s *Service) AbrirChamado(ctx context.Context, conversa uuid.UUID, in CorreioChamadoEntrada) (CorreioChamadoAberto, error) {
	var out CorreioChamadoAberto
	if _, err := s.dono(ctx); err != nil {
		return out, err
	}
	motivo, err := plataforma.MotivoObrigatorio(in.Motivo)
	if err != nil {
		return out, err
	}
	err = s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		a := acaoConversa("correio.chamado", conversa, motivo)
		a.EmpresaID = in.EmpresaID
		p, de, ja, err := previaChamado(ctx, tx, conversa, in.MensagemID)
		if err != nil {
			return a, err
		}
		if ja != nil {
			return a, apperr.Conflict(p.Motivo)
		}
		if !p.Disponivel {
			return a, apperr.Conflict(p.Motivo)
		}
		achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT id, numero FROM app_console_suporte_abrir($1,$2,$3,$4,$5,$6,$7)`,
			uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), in.EmpresaID, de, "email-"+strings.ReplaceAll(in.MensagemID.String(), "-", ""), p.Assunto, p.Texto),
			&out.ChamadoID, &out.Numero)
		if err != nil {
			return a, err
		}
		if !achou {
			return a, apperr.Conflict(naoIdentificado)
		}
		_, err = tx.Exec(ctx, `UPDATE plataforma_correio_conversas SET empresa_id = $2, chamado_id = $3 WHERE id = $1`, conversa, in.EmpresaID, out.ChamadoID)
		return a, err
	})
	return out, err
}

// BaixarAnexo entrega o arquivo como download, sem deixar nada rodar no navegador.
func (s *Service) BaixarAnexo(ctx context.Context, id uuid.UUID) (*httpapi.ArquivoOut, error) {
	d, err := s.dono(ctx)
	if err != nil {
		return nil, err
	}
	a, dados, err := s.Anexo(ctx, id)
	if err != nil {
		return nil, err
	}
	s.console.AuditarLeitura(ctx, d, telaCorreio, map[string]any{"anexo": id})
	out := httpapi.Arquivo("application/octet-stream", a.Nome, dados)
	out.NoSniff, out.CSP = "nosniff", "default-src 'none'"
	return out, nil
}
