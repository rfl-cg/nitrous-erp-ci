package exportacao

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/seguranca"
)

// Exportacao é uma linha do histórico.
type Exportacao struct {
	ID              uuid.UUID  `json:"id"`
	Status          string     `json:"status" enum:"gerando,pronta,falhou,expirada"`
	NaFila          bool       `json:"na_fila" doc:"Gerando, mas a montagem ainda não começou (outra empresa está sendo exportada)"`
	Erro            string     `json:"erro"`
	Progresso       int        `json:"progresso" doc:"Arquivos já gravados no ZIP"`
	QtdArquivos     int        `json:"qtd_arquivos"`
	Bytes           int64      `json:"bytes"`
	SHA256          string     `json:"sha256" doc:"Impressão do ZIP, para conferir depois do download"`
	NomeArquivo     string     `json:"nome_arquivo"`
	Disponivel      bool       `json:"disponivel" doc:"O ZIP está pronto, guardado e ainda vale"`
	ExpiraEm        *time.Time `json:"expira_em" doc:"Até quando o ZIP pode ser baixado (7 dias depois de pronto)"`
	BaixadoEm       *time.Time `json:"baixado_em"`
	EmailStatus     string     `json:"email_status" enum:"enviado,falhou,sem_servidor," doc:"Aviso por e-mail a quem pediu"`
	SolicitanteNome string     `json:"solicitante_nome"`
	MinhaExportacao bool       `json:"minha" doc:"Quem está logado foi quem pediu (só quem pediu baixa)"`
	CriadoEm        time.Time  `json:"criado_em"`
	IniciadoEm      *time.Time `json:"iniciado_em" doc:"Quando a montagem começou de verdade"`
}

// Situacao é o que a tela de segurança mostra: o histórico e quando dá para pedir de novo.
type Situacao struct {
	Exportacoes []Exportacao `json:"exportacoes"`
	PodePedirEm *time.Time   `json:"pode_pedir_em" doc:"Vazio = pode pedir agora; senão, quando o limite de um pedido por dia libera"`
	EmAndamento bool         `json:"em_andamento"`
	DiasValidos int          `json:"dias_validos"`
}

// PedirInput: a senha atual (e o código de duas etapas, se a pessoa tem) reconfirmam quem pede.
type PedirInput struct {
	Senha  string `json:"senha" minLength:"1" writeOnly:"true" doc:"Senha atual de quem pede"`
	Codigo string `json:"codigo,omitempty" required:"false" maxLength:"20" writeOnly:"true" doc:"Código do aplicativo autenticador, de recuperação ou enviado por WhatsApp/e-mail (obrigatório se há um segundo fator ligado)"`
	Metodo string `json:"metodo,omitempty" required:"false" enum:"app,enviado" doc:"app (padrão) ou enviado: código recebido por WhatsApp ou e-mail (POST /auth/2fa/codigo/enviar)"`
}

// LinkDownload é o endereço de uso único que baixa o ZIP.
type LinkDownload struct {
	URL      string `json:"url" doc:"Caminho (a partir da raiz do site) que baixa o ZIP uma vez; vale poucos minutos"`
	ExpiraEm int    `json:"expira_em" doc:"Validade do link em segundos"`
}

const colunasExportacao = `id, status, iniciado_em IS NULL AND status = 'gerando', erro, progresso, qtd_arquivos, bytes, sha256, nome_arquivo, arquivo <> '' AND status = 'pronta' AND expira_em > now(), expira_em, baixado_em,
	email_status, solicitante_nome, solicitante_id = $1, created_at, iniciado_em`

func lerExportacao(row pgx.Row) (Exportacao, error) {
	var e Exportacao
	err := row.Scan(&e.ID, &e.Status, &e.NaFila, &e.Erro, &e.Progresso, &e.QtdArquivos, &e.Bytes, &e.SHA256, &e.NomeArquivo, &e.Disponivel, &e.ExpiraEm, &e.BaixadoEm, &e.EmailStatus, &e.SolicitanteNome, &e.MinhaExportacao, &e.CriadoEm, &e.IniciadoEm)
	if e.Status == StatusPronta && !e.Disponivel {
		e.Status = StatusExpirada
	}
	if e.Status == StatusGerando && e.IniciadoEm != nil && time.Since(*e.IniciadoEm) > maxGerando {
		e.Status, e.Erro = StatusFalhou, "A geração foi interrompida. Peça de novo."
	}
	return e, err
}

// exigirAdmin: só quem administra a empresa («*»), numa sessão do navegador (canal da API web, nunca o MCP). Chave de API, OAuth do MCP e
// o contador nunca passam.
func exigirAdmin(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.PrincipalUsuario(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || (p.Canal != "" && p.Canal != "api") || !slices.Contains(p.Perms, "*") {
		return p, apperr.Forbidden("Só quem administra a empresa, entrando pelo navegador, pode exportar os dados.")
	}
	return p, nil
}

// conferirCapacidade recusa o pedido quando o servidor não aguenta: pouco espaço livre no disco da montagem (o ZIP temporário e o
// guardado, mais uma folga) ou ZIP demais guardados somando as empresas.
func (s *Service) conferirCapacidade(ctx context.Context) error {
	dir := s.tmpDir
	if dir == "" {
		dir = "."
	}
	if err := s.garantirPasta(); err != nil {
		return err
	}
	livre, err := s.livre(dir)
	if err == nil && livre < 2*s.limite+s.folga {
		slog.Warn("exportação da empresa: pouco espaço em disco", "livre", livre, "exigido", 2*s.limite+s.folga)
		return apperr.Conflict("O servidor está sem espaço livre para gerar a exportação agora. Tente de novo mais tarde; se continuar, fale com o suporte.")
	}
	var guardado int64
	if err := s.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(bytes), 0)::bigint FROM exportacoes_empresa WHERE arquivo <> ''`).Scan(&guardado); err != nil {
		return err
	}
	if guardado+s.limite > s.global {
		return apperr.Conflict("O servidor guarda exportações demais neste momento. Tente de novo mais tarde (os arquivos vencem em 7 dias).")
	}
	return nil
}

// alertar avisa todos os administradores (alerta de segurança, mesmo fato na mesma transação).
func alertar(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, titulo, texto string) error {
	p := quem(ctx)
	_, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: tipo, Chave: "exportacao:" + id.String() + ":" + tipo, UserID: p.UserID, Titulo: titulo, Texto: texto,
		IP: authctx.IP(ctx), Detalhe: map[string]any{"exportacao": id.String()}})
	return err
}

// Pedir reconfirma a identidade, confere os limites (um pedido por vez, um por dia, espaço e capacidade) e dispara a montagem em segundo plano.
func (s *Service) Pedir(ctx context.Context, in PedirInput) (Exportacao, error) {
	p, err := exigirAdmin(ctx)
	if err != nil {
		return Exportacao{}, err
	}
	// Antes de qualquer outra coisa: a reconfirmação passa pelo limite de tentativas da senha atual e pelo bloqueio do código.
	if err := s.ident.ConfirmarIdentidade(ctx, in.Senha, in.Codigo, in.Metodo); err != nil {
		return Exportacao{}, err
	}
	if err := s.conferirCapacidade(ctx); err != nil {
		return Exportacao{}, err
	}
	id := uuid.Must(uuid.NewV7())
	var out Exportacao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Um pedido por vez por empresa: a trava serializa dois pedidos que chegam juntos.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 5503))`); err != nil {
			return err
		}
		var andamento int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM exportacoes_empresa WHERE status = 'gerando' AND coalesce(iniciado_em, created_at) > now() - make_interval(secs => $1)`, maxGerando.Seconds()).Scan(&andamento); err != nil {
			return err
		}
		if andamento > 0 {
			return apperr.Conflict("Já há uma exportação sendo gerada. Espere ela ficar pronta.")
		}
		// Um pedido por dia: o que falhou não conta (a empresa pode tentar de novo).
		var ultimo *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM exportacoes_empresa WHERE status <> 'falhou'`).Scan(&ultimo); err != nil {
			return err
		}
		if ultimo != nil {
			if liberaEm := ultimo.Add(Intervalo); s.agora().Before(liberaEm) {
				return apperr.TooManyRequests("A empresa já pediu uma exportação nas últimas 24 horas. Peça de novo a partir de "+liberaEm.In(brt).Format("02/01/2006 15:04")+".", liberaEm.Sub(s.agora()))
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO exportacoes_empresa (id, tenant_id, solicitante_id, solicitante_nome) VALUES ($1, app_tenant(), $2, $3)`, id, p.UserID, p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "exportacao_empresa", id, "solicitada", map[string]any{"ip": authctx.IP(ctx)}); err != nil {
			return err
		}
		if err := alertar(ctx, tx, seguranca.ExportacaoPedida, id, "Exportação dos dados da empresa pedida por "+p.Nome, p.Nome+" pediu o ZIP com todos os dados da empresa. Se não foi uma pessoa de confiança, troque as senhas dos administradores."); err != nil {
			return err
		}
		out, err = lerExportacao(tx.QueryRow(ctx, `SELECT `+colunasExportacao+` FROM exportacoes_empresa WHERE id = $2`, p.UserID, id))
		return err
	})
	if err != nil {
		return Exportacao{}, err
	}
	s.jobs.Add(1)
	jobs.Go(ctx, "exportação da empresa: montagem", func() {
		defer s.jobs.Done()
		s.executar(context.WithoutCancel(ctx), id)
	}, "exportacao", id)
	return out, nil
}

// Estado devolve o histórico (as últimas 20) e quando dá para pedir de novo.
func (s *Service) Estado(ctx context.Context) (Situacao, error) {
	p, err := exigirAdmin(ctx)
	if err != nil {
		return Situacao{}, err
	}
	out := Situacao{Exportacoes: []Exportacao{}, DiasValidos: int(Validade / (24 * time.Hour))}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasExportacao+` FROM exportacoes_empresa ORDER BY created_at DESC LIMIT 20`, p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e, err := lerExportacao(rows)
			if err != nil {
				return err
			}
			out.Exportacoes = append(out.Exportacoes, e)
			if e.Status == StatusGerando {
				out.EmAndamento = true
			}
			if e.Status != StatusFalhou && out.PodePedirEm == nil {
				if libera := e.CriadoEm.Add(Intervalo); s.agora().Before(libera) {
					out.PodePedirEm = &libera
				}
			}
		}
		return rows.Err()
	})
	return out, err
}

// Obter devolve uma exportação (o progresso, enquanto ela é gerada).
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (Exportacao, error) {
	p, err := exigirAdmin(ctx)
	if err != nil {
		return Exportacao{}, err
	}
	var out Exportacao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerExportacao(tx.QueryRow(ctx, `SELECT `+colunasExportacao+` FROM exportacoes_empresa WHERE id = $2`, p.UserID, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Exportação")
		}
		return err
	})
	return out, err
}

// Arquivo é o ZIP pronto, para ler em fluxo (quem recebe fecha o Corpo).
type Arquivo struct {
	Nome    string
	Corpo   io.ReadCloser
	Tamanho int64
	SHA256  string
}

// AutorizarDownload reconfirma a identidade de quem pediu e devolve um link de uso único (poucos minutos) que baixa o ZIP em fluxo. Só
// quem pediu a exportação baixa; outro administrador precisa pedir a dele.
func (s *Service) AutorizarDownload(ctx context.Context, id uuid.UUID, in PedirInput) (LinkDownload, error) {
	p, err := exigirAdmin(ctx)
	if err != nil {
		return LinkDownload{}, err
	}
	if err := s.ident.ConfirmarIdentidade(ctx, in.Senha, in.Codigo, in.Metodo); err != nil {
		return LinkDownload{}, err
	}
	nonce := uuid.New()
	ate := s.agora().Add(ValidadeLinkDownload)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var solicitante uuid.UUID
		var chave, status string
		var expira *time.Time
		err := tx.QueryRow(ctx, `SELECT solicitante_id, arquivo, status, expira_em FROM exportacoes_empresa WHERE id = $1 FOR UPDATE`, id).Scan(&solicitante, &chave, &status, &expira)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Exportação")
		}
		if err != nil {
			return err
		}
		switch {
		case solicitante != p.UserID:
			return apperr.Forbidden("Só quem pediu esta exportação pode baixá-la.")
		case status == StatusGerando:
			return apperr.Conflict("A exportação ainda está sendo gerada.")
		case status != StatusPronta || chave == "" || expira == nil:
			return apperr.Conflict("O arquivo desta exportação não está disponível. Peça uma nova exportação.")
		case !s.agora().Before(*expira):
			return apperr.Conflict("O prazo desta exportação acabou (ela vale 7 dias). Peça uma nova exportação.")
		}
		if _, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET download_nonce = $2, download_ate = $3 WHERE id = $1`, id, nonce, ate); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "exportacao_empresa", id, "download_autorizado", map[string]any{"ip": authctx.IP(ctx)})
	})
	if err != nil {
		return LinkDownload{}, err
	}
	return LinkDownload{URL: "/v1/publico/exportacao-empresa/" + s.assinar(p.TenantID, id, nonce, ate), ExpiraEm: int(ValidadeLinkDownload.Seconds())}, nil
}

func (s *Service) chave() []byte { return []byte("exportacao-empresa:" + s.segredo) }

func (s *Service) mac(payload string) string { return segredo.HMACHex(s.chave(), []byte(payload)) }

// assinar gera o token do link de uso único: empresa, exportação, número de uso único e validade, com HMAC.
func (s *Service) assinar(tenant, id, nonce uuid.UUID, ate time.Time) string {
	payload := fmt.Sprintf("%s.%s.%s.%d", tenant, id, nonce, ate.Unix())
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + s.mac(payload)
}

func (s *Service) conferirToken(token string) (tenant, id, nonce uuid.UUID, err error) {
	invalido := apperr.NotFound("Exportação")
	b64, assinatura, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return uuid.Nil, uuid.Nil, uuid.Nil, invalido
	}
	raw, e := base64.RawURLEncoding.DecodeString(b64)
	if e != nil || !segredo.HMACHexIgual(s.chave(), assinatura, raw) {
		return uuid.Nil, uuid.Nil, uuid.Nil, invalido
	}
	partes := strings.Split(string(raw), ".")
	if len(partes) != 4 {
		return uuid.Nil, uuid.Nil, uuid.Nil, invalido
	}
	var exp int64
	var e1, e2, e3 error
	tenant, e1 = uuid.Parse(partes[0])
	id, e2 = uuid.Parse(partes[1])
	nonce, e3 = uuid.Parse(partes[2])
	if _, e := fmt.Sscan(partes[3], &exp); e != nil || e1 != nil || e2 != nil || e3 != nil || s.agora().Unix() > exp {
		return uuid.Nil, uuid.Nil, uuid.Nil, invalido
	}
	return tenant, id, nonce, nil
}

// BaixarPorLink entrega o ZIP do link de uso único gerado por AutorizarDownload, em fluxo. O link vale poucos minutos e uma vez só.
// Cada download fica na auditoria e vira alerta de segurança para os administradores.
func (s *Service) BaixarPorLink(ctx context.Context, token string) (Arquivo, error) {
	tenant, id, nonce, err := s.conferirToken(token)
	if err != nil {
		return Arquivo{}, err
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Exportação dos dados (link de uso único)", Tipo: "cliente", Canal: "link"})
	var a Arquivo
	var chave, quemPediu string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// O uso único: o número do link some na mesma instrução que o confere.
		err := tx.QueryRow(ctx, `UPDATE exportacoes_empresa SET download_nonce = NULL, download_ate = NULL, baixado_em = now()
			WHERE id = $1 AND download_nonce = $2 AND download_ate > now() AND status = 'pronta' AND arquivo <> '' AND expira_em > now()
			RETURNING nome_arquivo, arquivo, bytes, sha256, solicitante_nome`, id, nonce).Scan(&a.Nome, &chave, &a.Tamanho, &a.SHA256, &quemPediu)
		if err != nil {
			return apperr.NotFound("Exportação")
		}
		if err := audit.Log(ctx, tx, "exportacao_empresa", id, "baixada", map[string]any{"ip": authctx.IP(ctx)}); err != nil {
			return err
		}
		return alertar(ctx, tx, seguranca.ExportacaoBaixada, id, "Exportação dos dados da empresa baixada", "O ZIP com todos os dados da empresa, pedido por "+quemPediu+", foi baixado.")
	})
	if err != nil {
		slog.Warn("exportação da empresa: link recusado", "exportacao", id, "ip", authctx.IP(ctx))
		return Arquivo{}, err
	}
	r, err := s.abrir(ctx, chave)
	if err != nil {
		return Arquivo{}, apperr.Conflict("O arquivo desta exportação não está mais guardado. Peça uma nova exportação.")
	}
	a.Corpo = r
	return a, nil
}

// guardar grava o ZIP no armazenamento, em fluxo quando ele sabe (o disco sabe), sem copiá-lo para a memória.
func (s *Service) guardar(ctx context.Context, chave string, r io.Reader) error {
	if st, ok := s.st.(storage.Streamer); ok {
		return st.PutStream(ctx, chave, r)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return s.st.Put(ctx, chave, b)
}

// abrir devolve um arquivo guardado para ler em fluxo.
func (s *Service) abrir(ctx context.Context, chave string) (io.ReadCloser, error) {
	if st, ok := s.st.(storage.Streamer); ok {
		return st.Open(ctx, chave)
	}
	b, err := s.st.Get(ctx, chave)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

var brt = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*3600)
	}
	return l
}()
