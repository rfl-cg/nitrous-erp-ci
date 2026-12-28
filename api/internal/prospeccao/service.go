package prospeccao

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/turnstile"
	"nitrous/api/internal/rotas"
)

type Service struct {
	db       *db.DB
	cad      *cadastros.Service
	tilesURL string
	pmtiles  string
	leitor   Leitor // leitura da fachada por IA (LX-06b); nil = sem IA

	limiteLeitura *limite.Limitador
	lendo         leiturasEmCurso

	// CRM-G10: formulário público de leads
	appURL        string
	turnstile     func() *turnstile.Verificador // o mesmo verificador do cadastro (EMP-01); nil = desafio desligado (o limite e a armadilha continuam)
	limiteIP      *limite.Limitador             // envios por IP
	limiteLerIP   *limite.Limitador             // aberturas da página por IP (link que não existe também gasta o IP: não dá para varrer links)
	limiteEmpresa *limite.Limitador             // envios por link (hash do token, antes de consultar o banco)
	limiteLerLink *limite.Limitador             // aberturas da página por link
}

// tetoLimites segura a memória dos limitadores do formulário público: quem inventa links sem parar não a faz crescer sem fim.
const tetoLimites = 50_000

func novoLimitadorLead(max int) *limite.Limitador {
	l := limite.NovoLimitador(max, time.Hour)
	l.Teto = tetoLimites
	return l
}

func New(d *db.DB, cad *cadastros.Service, tilesURL string) *Service {
	return &Service{db: d, cad: cad, tilesURL: tilesURL, limiteLeitura: novoLimiteLeitura(),
		limiteIP: novoLimitadorLead(formulariosPorIPHora), limiteLerIP: novoLimitadorLead(formulariosPorIPHora * leiturasPorEnvio),
		limiteEmpresa: novoLimitadorLead(formulariosPorEmpresaHora), limiteLerLink: novoLimitadorLead(formulariosPorEmpresaHora * leiturasPorEnvio)}
}

// ComURLApp informa o endereço do app, de onde sai o link do formulário público de leads.
func (s *Service) ComURLApp(url string) *Service { s.appURL = url; return s }

// ComLimiteIP troca o teto de envios do formulário por IP e hora (padrão 10). A API passa o mesmo teto do cadastro público
// (NITROUS_LIMITE_CADASTRO_IP_HORA), que o E2E e a CI sobem porque tudo sai do mesmo IP; zero mantém o padrão.
func (s *Service) ComLimiteIP(porHora int) *Service {
	if porHora > 0 {
		s.limiteIP, s.limiteLerIP = novoLimitadorLead(porHora), novoLimitadorLead(porHora*leiturasPorEnvio)
	}
	return s
}

// ComTurnstile liga o desafio no formulário público de leads. Recebe quem entrega o verificador do cadastro (o mesmo, lido a cada
// pedido); sem ele, ou com ele nulo, o desafio fica desligado.
func (s *Service) ComTurnstile(v func() *turnstile.Verificador) *Service { s.turnstile = v; return s }

func (s *Service) verificador() *turnstile.Verificador {
	if s.turnstile == nil {
		return nil
	}
	return s.turnstile()
}

// ComPMTiles informa o arquivo PMTiles do mapa vetorial (MAPA-01); vazio mantém o mapa raster.
func (s *Service) ComPMTiles(url string) *Service { s.pmtiles = url; return s }

func usuario(ctx context.Context) uuid.UUID {
	p := authctx.Atual(ctx)
	if p.UserID != uuid.Nil {
		return p.UserID
	}
	return p.LojasDe
}

func admin(ctx context.Context) error {
	p := authctx.Atual(ctx)
	if !p.Can("*") || p.Tipo != "usuario" || p.Canal == "mcp" {
		return apperr.Forbidden("Somente administradores podem realizar esta ação.")
	}
	return nil
}

func (s *Service) Listar(ctx context.Context, f FiltroProspeccao) (httpapi.Page[Prospeccao], error) {
	jan := db.NovaJanela(f.Page, f.PerPage, 100, 500)
	out := httpapi.Page[Prospeccao]{Items: []Prospeccao{}, Page: jan.Page, PerPage: jan.Per}
	if err := perms.Require(ctx, PermVer); err != nil {
		return out, err
	}
	if f.Arquivadas {
		if err := admin(ctx); err != nil {
			return out, err
		}
	}
	ordem := "p.nome"
	if f.Sort == "criado_em" {
		ordem = "p.criado_em"
	}
	ordem += " " + db.DirecaoDe(f.Order)
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		doc, err := cadastros.FiltroExtras(ctx, tx, "prospeccao", f.Campo)
		if err != nil {
			return err
		}
		args := []any{f.Arquivadas, strings.TrimSpace(f.Bairro), f.SemTelefone, f.NuncaVisitado, f.SemDono, f.Minhas, usuario(ctx), strings.TrimSpace(f.Q), db.Contem(strings.TrimSpace(f.Q)), f.Origem, doc}
		// PERM-06: escopo de registro (hoje a prospecção é coletiva; só uma regra de escopos_registro, com o módulo ativo, restringe)
		pred, err := acesso.Escopo(ctx, tx, acesso.DomProspeccao, acesso.OpVer)
		if err != nil {
			return err
		}
		filtro := filtro
		var cond string
		if cond, args = pred.AnexarA(args, "p"); cond != "" {
			filtro += " AND " + cond
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+origem+filtro, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, `SELECT `+colunas+origem+filtro+` ORDER BY `+ordem+`,p.id`+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Prospeccao, error) { return scan(r) })
		return err
	})
	return out, err
}

func (s *Service) Detalhe(ctx context.Context, id uuid.UUID) (ProspeccaoDetalhe, error) {
	var out ProspeccaoDetalhe
	if err := perms.Require(ctx, PermVer); err != nil {
		return out, err
	}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		var err error
		if out.Prospeccao, err = obter(ctx, tx, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT tipo,recado,em FROM prospeccao_eventos WHERE prospeccao_id=$1 ORDER BY em DESC,id DESC LIMIT 200`, id)
		if err != nil {
			return err
		}
		out.Historico, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ProspeccaoEvento])
		return err
	})
	return out, err
}

func pontoValido(lat, lng float64) bool {
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 && (lat != 0 || lng != 0)
}

func (s *Service) Proximas(ctx context.Context, lat, lng float64) ([]Prospeccao, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	if !pontoValido(lat, lng) {
		return nil, apperr.InvalidMsg("Informe um ponto válido.")
	}
	var out []Prospeccao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = proximas(ctx, tx, rotas.Ponto{Lat: lat, Lng: lng})
		return err
	})
	return out, err
}

func (s *Service) Criar(ctx context.Context, in ProspeccaoInput) (Prospeccao, error) {
	var out Prospeccao
	if err := perms.Require(ctx, PermEditar); err != nil {
		return out, err
	}
	pr := authctx.Atual(ctx)
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.ID == uuid.Nil {
		f.Add("id", "Informe o identificador gerado no aparelho.")
	}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da fachada.")
	}
	if !pontoValido(in.Lat, in.Lng) {
		f.Add("lat", "Informe um ponto válido.")
	}
	foto, msg := rotas.DecodificarFotoFachada(in.Foto)
	if in.Foto == "" {
		msg = "Adicione a foto da fachada."
	}
	if msg != "" {
		f.Add("foto", msg)
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, pr.LojaID); err != nil {
			return err
		}
		// Serializa o teste de proximidade e a inclusão entre as lojas da empresa.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('prospeccao:'||app_tenant()::text,0))`); err != nil {
			return err
		}
		p, err := obter(ctx, tx, in.ID, false)
		if err == nil {
			out = p
			return nil
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != apperr.KindNotFound {
			return err
		}
		if !in.ConfirmarDuplicidade {
			vizinhas, err := proximas(ctx, tx, rotas.Ponto{Lat: in.Lat, Lng: in.Lng})
			if err != nil {
				return err
			}
			if len(vizinhas) > 0 {
				return apperr.Invalid(map[string]string{"confirmar_duplicidade": "Já existe uma prospecção a até 50 m deste ponto."})
			}
		}
		extras := in.CamposExtras
		if extras == nil {
			extras = map[string]any{}
		}
		fe := apperr.Fields{}
		// o cadastro pode vir da fila sem sinal (o campo tornou-se obrigatório depois): confere tipo e formato, não «obrigatório»
		if err := cadastros.ValidarExtrasSe(ctx, tx, "prospeccao", extras, nil, fe, func(string) bool { return false }); err != nil {
			return err
		}
		if err := fe.Err(); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO prospeccoes(id,loja_id,criado_por,nome,telefone,porte,ramo,endereco,bairro,lat,lng,foto,cnpj,campos_extras)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, in.ID, pr.LojaID, usuario(ctx), in.Nome, strings.TrimSpace(in.Telefone), in.Porte, strings.TrimSpace(in.Ramo), strings.TrimSpace(in.Endereco), strings.TrimSpace(in.Bairro), in.Lat, in.Lng, foto, cnpjValido(in.CNPJ), extras); err != nil {
			return err
		}
		if err = evento(ctx, tx, in.ID, usuario(ctx), "criada", ""); err != nil {
			return err
		}
		out, err = obter(ctx, tx, in.ID, false)
		return err
	})
	return out, err
}

func (s *Service) Foto(ctx context.Context, id uuid.UUID) ([]byte, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	var foto []byte
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomProspeccao, acesso.OpVer, id, "Cadastro de prospecção"); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT foto FROM prospeccoes WHERE id=$1`, id).Scan(&foto)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Cadastro de prospecção")
		}
		return err
	})
	if err == nil && len(foto) == 0 { // lead (CRM-G10) e ficha anonimizada não têm foto
		return nil, apperr.NotFound("Foto")
	}
	return foto, err
}

func (s *Service) AtualizarSituacao(ctx context.Context, id uuid.UUID, acao string) error {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return err
	}
	if acao == "reaberta" {
		if err := admin(ctx); err != nil {
			return err
		}
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obter(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomProspeccao, acesso.OpEditar, id, "Cadastro de prospecção"); err != nil {
			return err
		}
		switch acao {
		case "visita":
			if p.SemInteresse || p.ClienteID != nil {
				return apperr.InvalidMsg("Esta prospecção está encerrada.")
			}
			_, err = tx.Exec(ctx, `UPDATE prospeccoes SET visitado_em=now() WHERE id=$1`, id)
		case "sem_interesse", "reaberta":
			arquivar := acao == "sem_interesse"
			if p.SemInteresse == arquivar {
				return nil
			}
			_, err = tx.Exec(ctx, `UPDATE prospeccoes SET sem_interesse=$2 WHERE id=$1`, id, arquivar)
		default:
			return apperr.InvalidMsg("Ação inválida.")
		}
		if err != nil {
			return err
		}
		return evento(ctx, tx, id, usuario(ctx), acao, "")
	})
}

func (s *Service) Vendedores(ctx context.Context) ([]VendedorProspeccao, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var out []VendedorProspeccao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,nome FROM funcionarios WHERE ativo AND deleted_at IS NULL AND user_id IS NOT NULL ORDER BY nome,id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[VendedorProspeccao])
		return err
	})
	return out, err
}

func confereVendedor(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var existe bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funcionarios WHERE id=$1 AND ativo AND deleted_at IS NULL AND user_id IS NOT NULL)`, id).Scan(&existe)
	if err == nil && !existe {
		return apperr.Invalid(map[string]string{"vendedor_id": "Selecione um vendedor ativo com acesso ao sistema."})
	}
	return err
}

func (s *Service) Encaminhar(ctx context.Context, id uuid.UUID, in EncaminharProspeccao) (Prospeccao, error) {
	var out Prospeccao
	if err := admin(ctx); err != nil {
		return out, err
	}
	pr := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obter(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.SemInteresse || p.ClienteID != nil {
			return apperr.InvalidMsg("Esta prospecção está encerrada.")
		}
		if err = confereVendedor(ctx, tx, in.VendedorID); err != nil {
			return err
		}
		var rota *uuid.UUID
		if in.PorNaRota == nil || *in.PorNaRota {
			rota, err = proximaRota(ctx, tx, in.VendedorID, pr.LojaID, br.Hoje(), usuario(ctx))
			if err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE prospeccoes SET vendedor_id=$2,rota_id=$3 WHERE id=$1`, id, in.VendedorID, rota); err != nil {
			return err
		}
		if err = evento(ctx, tx, id, usuario(ctx), "encaminhada", strings.TrimSpace(in.Recado)); err != nil {
			return err
		}
		out, err = obter(ctx, tx, id, false)
		return err
	})
	return out, err
}

func (s *Service) Converter(ctx context.Context, id uuid.UUID, in cadastros.PessoaInput) (cadastros.Pessoa, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return cadastros.Pessoa{}, err
	}
	if err := perms.Require(ctx, "cadastros.clientes.criar"); err != nil {
		return cadastros.Pessoa{}, err
	}
	if err := perms.Require(ctx, "cadastros.clientes.ver"); err != nil {
		return cadastros.Pessoa{}, err
	}
	var cliente uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obter(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.ClienteID != nil {
			cliente = *p.ClienteID
			return nil
		}
		if p.SemInteresse {
			return apperr.InvalidMsg("Reabra a prospecção antes de converter.")
		}
		in.VendedorID = p.VendedorID
		if in.VendedorID == nil {
			vend, achou, err := db.FuncionarioAtivoDoUsuario(ctx, tx, usuario(ctx))
			if err != nil {
				return err
			}
			if !achou {
				return apperr.InvalidMsg("Vincule sua conta a um vendedor ou encaminhe a prospecção antes de converter.")
			}
			in.VendedorID = &vend
		}
		if err = confereVendedor(ctx, tx, *in.VendedorID); err != nil {
			return err
		}
		cliente, err = s.cad.CriarClienteNaTransacao(ctx, tx, in)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE prospeccoes SET cliente_id=$2,vendedor_id=$3 WHERE id=$1`, id, cliente, in.VendedorID); err != nil {
			return err
		}
		if pontoValido(p.Lat, p.Lng) { // lead (CRM-G10) não tem ponto no mapa: nada de âncora em 0,0
			if _, err = tx.Exec(ctx, `INSERT INTO cliente_ancoras(pessoa_id,lat,lng,origem) VALUES($1,$2,$3,'manual')`, cliente, p.Lat, p.Lng); err != nil {
				return err
			}
		}
		return evento(ctx, tx, id, usuario(ctx), "convertida", "")
	})
	if err != nil {
		return cadastros.Pessoa{}, err
	}
	return s.cad.Obter(ctx, cadastros.Cliente, cliente)
}

func (s *Service) Apagar(ctx context.Context, id uuid.UUID) error {
	if err := admin(ctx); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obter(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM prospeccoes WHERE id=$1`, id); err != nil {
			return err
		}
		dados := map[string]any{"origem": p.Origem}
		if p.Origem == OrigemCampo { // lead é pessoa: o nome não fica no histórico depois de apagada (LGPD)
			dados["nome"] = p.Nome
		}
		return audit.Log(ctx, tx, "prospeccao", id, "excluida", dados)
	})
}
