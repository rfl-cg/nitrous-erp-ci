package plataforma

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	ipmasc "nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- Proteção (CD-45) ----------
// Bloqueio de endereço, somente leitura de emergência e encerramento de sessões. Tudo só existe depois de o dono agir, com motivo e
// registro na auditoria.

const chaveSomenteLeitura = "somente_leitura_geral"

// MsgSomenteLeituraGeral é o que a pessoa lê ao tentar gravar durante a somente leitura de emergência.
const MsgSomenteLeituraGeral = "O sistema está temporariamente em modo somente consulta por decisão do suporte do Nitrous. As consultas e o acesso continuam disponíveis; registre a operação novamente mais tarde."

type somenteLeituraGravada struct {
	Ligada      bool       `json:"ligada"`
	Justificada string     `json:"motivo,omitempty"`
	Desde       *time.Time `json:"desde,omitempty"`
}

type BloqueioEndereco struct {
	ID        uuid.UUID  `json:"id"`
	Endereco  string     `json:"endereco" doc:"Endereço ou rede bloqueada"`
	Descricao string     `json:"motivo"`
	CriadoEm  time.Time  `json:"criado_em"`
	CriadoPor string     `json:"criado_por"`
	ExpiraEm  *time.Time `json:"expira_em,omitempty"`
}

type SomenteLeituraEstado struct {
	Ligada      bool       `json:"ligada"`
	Justificada string     `json:"motivo"`
	Desde       *time.Time `json:"desde,omitempty"`
}

type Protecao struct {
	EnderecoAtual     string               `json:"endereco_atual" doc:"O endereço de quem está no console; ele não pode ser bloqueado"`
	BloqueioDesligado bool                 `json:"bloqueio_desligado" doc:"true: a variável do servidor desativa o bloqueio, mesmo com endereços cadastrados"`
	Bloqueios         []BloqueioEndereco   `json:"bloqueios"`
	SomenteLeitura    SomenteLeituraEstado `json:"somente_leitura"`
}

type BloqueioEntrada struct {
	Endereco string `json:"endereco" maxLength:"60" doc:"Endereço IP ou rede (ex.: 203.0.113.7 ou 203.0.113.0/24)"`
	Dias     int    `json:"dias,omitempty" minimum:"0" maximum:"365" doc:"0 = sem prazo"`
	Motivo   string `json:"motivo" maxLength:"300"`
}

type RemoverBloqueioEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
}

type SomenteLeituraEntrada struct {
	Ligada bool   `json:"ligada"`
	Motivo string `json:"motivo" maxLength:"300"`
}

type EncerrarSessoesEntrada struct {
	EmpresaID string `json:"empresa_id,omitempty" doc:"Encerra as sessões de todos os usuários da empresa"`
	Email     string `json:"email,omitempty" maxLength:"254" doc:"Encerra as sessões de um usuário"`
	Motivo    string `json:"motivo" maxLength:"300"`
}

type SessoesEncerradas struct {
	Sessoes  int `json:"sessoes" doc:"Sessões encerradas"`
	Usuarios int `json:"usuarios" doc:"Usuários alcançados"`
}

// redeDe lê o que o dono digitou. Recusa redes privadas, do próprio servidor e redes grandes demais: um erro de digitação não pode
// tirar o sistema do ar.
func redeDe(texto string) (netip.Prefix, string) {
	texto = strings.TrimSpace(texto)
	var p netip.Prefix
	if strings.Contains(texto, "/") {
		v, err := netip.ParsePrefix(texto)
		if err != nil {
			return p, "Informe um endereço IP ou uma rede válida."
		}
		p = v.Masked()
	} else {
		ip, err := netip.ParseAddr(texto)
		if err != nil || ip.Zone() != "" {
			return p, "Informe um endereço IP ou uma rede válida."
		}
		ip = ip.Unmap()
		p = netip.PrefixFrom(ip, ip.BitLen())
	}
	ip := p.Addr()
	switch {
	case ip.Is4In6():
		return p, "Informe o endereço no formato IPv4."
	case !ip.IsGlobalUnicast() || ip.IsPrivate():
		return p, "Endereços internos, privados ou do próprio servidor não podem ser bloqueados."
	case ip.Is4() && p.Bits() < 16, !ip.Is4() && p.Bits() < 48:
		return p, "A rede é grande demais. Use no mínimo /16 (IPv4) ou /48 (IPv6)."
	}
	return p, ""
}

func (s *Service) Protecao(ctx context.Context) (Protecao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Protecao{}, err
	}
	out := Protecao{Bloqueios: []BloqueioEndereco{}, BloqueioDesligado: s.ips == nil || s.ips.desligado}
	if ip, ok := enderecoDe(authctx.IP(ctx)); ok {
		out.EnderecoAtual = ip.String()
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		v, err := lerSomenteLeitura(ctx, tx)
		if err != nil {
			return err
		}
		out.SomenteLeitura = SomenteLeituraEstado(v)
		rows, err := tx.Query(ctx, `SELECT id, rede::text, descricao, criado_em, criado_por, expira_em FROM plataforma_bloqueios
			WHERE removido_em IS NULL AND (expira_em IS NULL OR expira_em > $1) ORDER BY criado_em DESC, id DESC LIMIT 500`, s.Now())
		if err != nil {
			return err
		}
		var b BloqueioEndereco
		_, err = pgx.ForEachRow(rows, []any{&b.ID, &b.Endereco, &b.Descricao, &b.CriadoEm, &b.CriadoPor, &b.ExpiraEm}, func() error {
			out.Bloqueios = append(out.Bloqueios, b)
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "protecao")
	return out, nil
}

func (s *Service) Bloquear(ctx context.Context, in BloqueioEntrada) (Protecao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Protecao{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	rede, msg := redeDe(in.Endereco)
	if msg == "" {
		if msg, err = s.recusaDaRede(ctx, d, rede); err != nil {
			return Protecao{}, err
		}
	}
	if msg != "" {
		f.Add("endereco", msg)
	}
	if in.Dias < 0 || in.Dias > 365 {
		f.Add("dias", "Informe de 0 (sem prazo) a 365 dias.")
	}
	if err := f.Err(); err != nil {
		return Protecao{}, err
	}
	agora := s.Now()
	var expira *time.Time
	if in.Dias > 0 {
		t := agora.AddDate(0, 0, in.Dias)
		expira = &t
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var repetido bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_bloqueios WHERE rede = $1::cidr AND removido_em IS NULL AND (expira_em IS NULL OR expira_em > $2))`,
			rede.String(), agora).Scan(&repetido); err != nil {
			return err
		}
		if repetido {
			return apperr.Conflict("Esse endereço já está bloqueado.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_bloqueios (id, rede, descricao, criado_em, criado_por, expira_em) VALUES ($1,$2::cidr,$3,$4,$5,$6)`,
			uuid.Must(uuid.NewV7()), rede.String(), motivo, agora, d.Email, expira); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "protecao.bloquear", AlvoTipo: "endereco", AlvoNome: rede.String(), Motivo: motivo, Dados: map[string]any{"dias": in.Dias}})
	})
	if err != nil {
		return Protecao{}, err
	}
	s.invalidarBloqueios()
	return s.Protecao(ctx)
}

// diasDeSessaoRecente: os endereços de onde o dono entrou no console neste período também não podem ser bloqueados.
const diasDeSessaoRecente = 30

// recusaDaRede diz por que a rede deixaria o próprio dono de fora ("" = pode).
func (s *Service) recusaDaRede(ctx context.Context, d Dono, rede netip.Prefix) (string, error) {
	// sem saber o endereço de quem pede, não há como garantir que ele não está na rede: nada é gravado
	atual, ok := enderecoDe(authctx.IP(ctx))
	if !ok {
		return "Não foi possível identificar o seu endereço atual, então o bloqueio não foi registrado.", nil
	}
	if rede.Contains(atual) {
		return "Essa rede inclui o seu endereço atual (" + atual.String() + "). Você ficaria sem acesso.", nil
	}
	var msg string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ip FROM plataforma_sessoes WHERE email = $1 AND entrou_em > $2`, d.Email, s.Now().AddDate(0, 0, -diasDeSessaoRecente))
		if err != nil {
			return err
		}
		var texto string
		_, err = pgx.ForEachRow(rows, []any{&texto}, func() error {
			if ip, ok := enderecoDe(texto); ok && rede.Contains(ip) {
				msg = "Essa rede inclui um endereço usado por você no console nos últimos 30 dias (" + ip.String() + "). Você ficaria sem acesso."
			}
			return nil
		})
		return err
	})
	return msg, err
}

// AlcanceDoBloqueio é quem a rede alcançaria, para o dono conferir antes de confirmar.
type AlcanceDoBloqueio struct {
	Endereco string   `json:"endereco"`
	Sessoes  int      `json:"sessoes" doc:"Sessões abertas com o mesmo começo de endereço (o sistema guarda só o começo)"`
	Empresas []string `json:"empresas" doc:"Empresas dessas sessões"`
}

func (s *Service) AlcanceDeRede(ctx context.Context, endereco string) (AlcanceDoBloqueio, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AlcanceDoBloqueio{}, err
	}
	p, msg := redeDe(endereco)
	if msg == "" {
		if msg, err = s.recusaDaRede(ctx, d, p); err != nil {
			return AlcanceDoBloqueio{}, err
		}
	}
	if msg != "" {
		return AlcanceDoBloqueio{}, apperr.Invalid(map[string]string{"endereco": msg})
	}
	out := AlcanceDoBloqueio{Endereco: p.String(), Empresas: []string{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// toda rede aceita (/16 ou menor; /48 ou menor no IPv6) cabe numa só faixa registrada
		rows, err := tx.Query(ctx, `SELECT tenant_id, count(DISTINCT family_id)::int FROM refresh_tokens
			WHERE ip_rede = $1 AND (revoked_at IS NULL OR revoked_at > now()) AND expires_at > now() GROUP BY tenant_id`, ipmasc.MascararIP(p.Addr().String()))
		if err != nil {
			return err
		}
		porEmpresa := map[uuid.UUID]int{}
		var id uuid.UUID
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error {
			porEmpresa[id] = n
			return nil
		}); err != nil {
			return err
		}
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		for id, n := range porEmpresa {
			out.Sessoes += n
			if e, ok := info[id]; ok {
				out.Empresas = append(out.Empresas, e.Nome)
			}
		}
		slices.Sort(out.Empresas)
		return nil
	})
	return out, err
}

func (s *Service) invalidarBloqueios() {
	if s.ips != nil {
		s.ips.invalidar()
	}
}

func (s *Service) Desbloquear(ctx context.Context, id uuid.UUID, in RemoverBloqueioEntrada) (Protecao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Protecao{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return Protecao{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var rede string
		err := tx.QueryRow(ctx, `UPDATE plataforma_bloqueios SET removido_em = $2 WHERE id = $1 AND removido_em IS NULL RETURNING rede::text`, id, s.Now()).Scan(&rede)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Bloqueio")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "protecao.desbloquear", AlvoTipo: "endereco", AlvoNome: rede, Motivo: motivo})
	})
	if err != nil {
		return Protecao{}, err
	}
	s.invalidarBloqueios()
	return s.Protecao(ctx)
}

// ---------- Somente leitura de emergência ----------

func lerSomenteLeitura(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (somenteLeituraGravada, error) {
	var v somenteLeituraGravada
	var bruto string
	err := q.QueryRow(ctx, `SELECT valor FROM plataforma_config WHERE chave = $1`, chaveSomenteLeitura).Scan(&bruto)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal([]byte(bruto), &v)
}

// emergencia diz se a somente leitura de emergência está ligada, com o mesmo cache curto das empresas bloqueadas. Falha de leitura
// mantém o último valor lido (antes da primeira leitura, desligada).
func (s *Service) emergencia(ctx context.Context) bool {
	agora := s.Now()
	s.mu.Lock()
	if !s.emergenciaT.IsZero() && agora.Sub(s.emergenciaT) >= 0 && agora.Sub(s.emergenciaT) < validadeBloqueadas {
		v := s.emergenciaLigada
		s.mu.Unlock()
		return v
	}
	// como a lista de endereços: uma ida ao banco por prazo, inclusive quando ela falha
	s.emergenciaT = agora
	s.mu.Unlock()
	s.leiturasEmergencia.Add(1)
	leitura, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoLeituraBloqio)
	defer cancela()
	// direto no pool, como estadoDe: quem chama pode já estar dentro de uma transação
	v, err := lerSomenteLeitura(leitura, s.db.Sys)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		slog.ErrorContext(ctx, "console: somente leitura de emergência", "err", err)
		return s.emergenciaLigada
	}
	s.emergenciaLigada = v.Ligada
	return v.Ligada
}

// LeiturasDaEmergencia é quantas vezes o estado foi lido do banco (os testes provam que a gravação comum não consulta a cada vez).
func (s *Service) LeiturasDaEmergencia() int64 { return s.leiturasEmergencia.Load() }

func (s *Service) SomenteLeituraGeral(ctx context.Context, in SomenteLeituraEntrada) (Protecao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Protecao{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return Protecao{}, err
	}
	v := somenteLeituraGravada{Ligada: in.Ligada}
	nome := "protecao.somente_leitura_desligar"
	if in.Ligada {
		agora := s.Now()
		v.Justificada, v.Desde, nome = motivo, &agora, "protecao.somente_leitura_ligar"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return Protecao{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`,
			chaveSomenteLeitura, string(b)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: nome, AlvoTipo: "config", AlvoNome: "somente leitura", Motivo: motivo})
	})
	if err != nil {
		return Protecao{}, err
	}
	s.mu.Lock()
	s.emergenciaT = time.Time{}
	s.mu.Unlock()
	return s.Protecao(ctx)
}

// ---------- Encerrar sessões ----------

// EncerrarSessoes derruba as sessões de login de um usuário ou de uma empresa. O próprio dono fica sempre de fora. Chaves de API e
// aplicativos conectados não são sessões e continuam valendo.
func (s *Service) EncerrarSessoes(ctx context.Context, in EncerrarSessoesEntrada) (SessoesEncerradas, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return SessoesEncerradas{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	email := texto.NormalizarEmail(in.Email)
	var empresa uuid.UUID
	switch {
	case (email == "") == (in.EmpresaID == ""):
		f.Add("email", "Informe o e-mail do usuário ou selecione uma empresa, nunca os dois.")
	case in.EmpresaID != "":
		if empresa, err = uuid.Parse(in.EmpresaID); err != nil {
			f.Add("empresa_id", "Selecione uma empresa válida.")
		}
	case email == texto.NormalizarEmail(d.Email):
		f.Add("email", "A própria sessão não pode ser encerrada nesta tela. Para sair, use «Sair» no menu.")
	}
	if err := f.Err(); err != nil {
		return SessoesEncerradas{}, err
	}
	out := SessoesEncerradas{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		alvo, campo := email, "email"
		filtro, arg := `lower(email) = $1`, any(email)
		if empresa != uuid.Nil {
			info, err := s.infoEmpresas(ctx, tx)
			if err != nil {
				return err
			}
			e, ok := info[empresa]
			if !ok {
				return apperr.NotFound("Empresa")
			}
			alvo, campo, filtro, arg = e.Nome, "empresa_id", `tenant_id = $1`, empresa
		}
		rows, err := tx.Query(ctx, `SELECT id FROM users WHERE `+filtro+` AND id <> $2`, arg, d.UserID) // x:ok sql: filtro constante
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return apperr.Invalid(map[string]string{campo: "Nenhum usuário encontrado além de você."})
		}
		out.Usuarios = len(ids)
		if out.Sessoes, err = iam.RevogarSessoesDe(ctx, tx, ids); err != nil {
			return err
		}
		a := Acao{Nome: "protecao.sessoes_encerrar", AlvoTipo: "usuario", AlvoNome: alvo, Motivo: motivo, EmpresaID: empresa,
			Dados: map[string]any{"sessoes": out.Sessoes, "usuarios": out.Usuarios}}
		if empresa != uuid.Nil {
			a.AlvoTipo = "empresa"
		}
		return s.auditarTx(ctx, tx, d, a)
	})
	return out, err
}
