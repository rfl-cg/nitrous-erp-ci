package concorrentes

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// Service é o monitor de preços. O handler HTTP e as ferramentas do MCP chamam estes mesmos métodos.
type Service struct {
	db       *db.DB
	leitor   Leitor
	arquivos storage.Storage
}

func NewService(d *db.DB, st storage.Storage, l Leitor) *Service {
	return &Service{db: d, arquivos: st, leitor: l}
}

const (
	PermVer     = "precos.concorrentes.ver"
	PermCriar   = "precos.concorrentes.criar"
	PermEditar  = "precos.concorrentes.editar"
	PermExcluir = "precos.concorrentes.excluir"
	PermConfig  = "precos.concorrentes.config"

	tetoPadraoMicroUSD = 1_000_000 // US$ 1,00 por dia
	maxPaginas         = 8
	maxArquivo         = 8 << 20
)

// ---------- tipos ----------

type MonitorEmpresa struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Ativo bool      `json:"ativo"`
}

// MonitorLinha é um produto de um encarte, na conferência (a IA leu; a pessoa corrige, liga e marca o que grava).
type MonitorLinha struct {
	Nome          string     `json:"nome" maxLength:"200"`
	Lido          string     `json:"lido,omitempty" maxLength:"200" doc:"Texto como estava no encarte"`
	PrecoCentavos int64      `json:"preco_centavos" minimum:"1" maximum:"100000000" doc:"Preço da embalagem cheia como é vendida (de todas as unidades do combo)"`
	Qtd           int        `json:"qtd" minimum:"1" maximum:"1000" doc:"Quantas unidades o preço cobre (combo, kit, leve N)"`
	Unidade       string     `json:"unidade" maxLength:"12"`
	ItemID        *uuid.UUID `json:"item_id,omitempty" doc:"Produto do cadastro vinculado"`
	ItemNome      string     `json:"item_nome,omitempty"`
	FotoID        *uuid.UUID `json:"foto_id,omitempty" readOnly:"true" doc:"Foto principal do produto vinculado (somente leitura)"`
	Ligacao       string     `json:"ligacao,omitempty" enum:"lembrada,sugerida," doc:"Como o item foi vinculado: lembrado de um envio anterior ou sugerido pelo nome (o usuário confirma)"`
}

type MonitorEnvio struct {
	ID             uuid.UUID      `json:"id"`
	EmpresaID      uuid.UUID      `json:"empresa_id"`
	Empresa        string         `json:"empresa"`
	Tipo           string         `json:"tipo" enum:"foto,pdf,print,texto,manual"`
	Status         string         `json:"status" enum:"rascunho,lido,gravado,descartado"`
	ValidoDe       string         `json:"valido_de,omitempty" doc:"AAAA-MM-DD"`
	ValidoAte      string         `json:"valido_ate,omitempty" doc:"AAAA-MM-DD"`
	Texto          string         `json:"texto,omitempty"`
	Paginas        int            `json:"paginas"`
	Linhas         []MonitorLinha `json:"linhas" doc:"As linhas lidas pela IA, à espera da conferência (vazio depois de gravar)"`
	LinhasLidas    int            `json:"linhas_lidas"`
	LinhasGravadas int            `json:"linhas_gravadas"`
	Provedor       string         `json:"provedor,omitempty"`
	Modelo         string         `json:"modelo,omitempty"`
	CustoMicroUSD  int64          `json:"custo_microusd" doc:"Gasto de IA deste envio, em micro-dólares"`
	Aviso          string         `json:"aviso,omitempty"`
	CriadoPorNome  string         `json:"criado_por_nome,omitempty"`
	CriadoEm       time.Time      `json:"criado_em"`
	GravadoEm      *time.Time     `json:"gravado_em,omitempty"`
}

type MonitorEnvioIn struct {
	EmpresaID uuid.UUID `json:"empresa_id"`
	Tipo      string    `json:"tipo" enum:"foto,pdf,print,texto,manual"`
	ValidoDe  string    `json:"valido_de,omitempty" doc:"AAAA-MM-DD"`
	ValidoAte string    `json:"valido_ate,omitempty" doc:"AAAA-MM-DD"`
	Texto     string    `json:"texto,omitempty" maxLength:"60000" doc:"Texto colado do encarte (tipo texto)"`
}

type MonitorGravarIn struct {
	Linhas []MonitorLinha `json:"linhas" maxItems:"300" doc:"Só as linhas conferidas que serão convertidas em preço"`
}

type MonitorGasto struct {
	Dia              string `json:"dia" doc:"AAAA-MM-DD (Brasília)"`
	HojeMicroUSD     int64  `json:"hoje_microusd"`
	TetoMicroUSD     int64  `json:"teto_diario_microusd"`
	RestanteMicroUSD int64  `json:"restante_microusd"`
	MesMicroUSD      int64  `json:"mes_microusd"`
	TetoAtingido     bool   `json:"teto_atingido"`
	LeituraIA        bool   `json:"leitura_ia" doc:"Há IA configurada para ler o encarte"`
}

type MonitorEnvioResumo struct {
	ID             uuid.UUID `json:"id"`
	Empresa        string    `json:"empresa"`
	Tipo           string    `json:"tipo"`
	Status         string    `json:"status"`
	Paginas        int       `json:"paginas"`
	LinhasLidas    int       `json:"linhas_lidas"`
	LinhasGravadas int       `json:"linhas_gravadas"`
	CustoMicroUSD  int64     `json:"custo_microusd"`
	CriadoPorNome  string    `json:"criado_por_nome,omitempty"`
	CriadoEm       time.Time `json:"criado_em"`
}

type MonitorEnviosPagina struct {
	Items            []MonitorEnvioResumo `json:"items"`
	Total            int                  `json:"total"`
	Page             int                  `json:"page"`
	PerPage          int                  `json:"per_page"`
	EnviosMes        int                  `json:"envios_mes"`
	PrecosMes        int                  `json:"precos_mes"`
	DescartadosMes   int                  `json:"descartados_mes" doc:"Linhas lidas que a conferência não gravou"`
	GastoMesMicroUSD int64                `json:"gasto_mes_microusd"`
}

// ---------- apoio ----------

func dataTexto(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func hoje() time.Time {
	n := time.Now().In(br.Fuso)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, br.Fuso)
}

// empresasMonitoradas só o monitor de concorrentes confere (DUP-67: as consultas moram no catálogo de platform/db).
var empresasMonitoradas = db.RegistrarEntidade("concorrentes.empresas", "monitor_empresas", "")

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{"itens": db.Itens, "empresas": empresasMonitoradas}

// confere verifica (com RLS) que todos os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, "Registro não encontrado.", ids...)
}

// ---------- empresas ----------

func (s *Service) ListarEmpresas(ctx context.Context) ([]MonitorEmpresa, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	out := []MonitorEmpresa{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, ativo FROM monitor_empresas ORDER BY ativo DESC, lower(nome)`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MonitorEmpresa])
		return err
	})
	if out == nil {
		out = []MonitorEmpresa{}
	}
	return out, err
}

func nomeEmpresa(nome string) (string, error) {
	nome = texto.Espacos(nome)
	if nome == "" || len([]rune(nome)) > 120 {
		return "", apperr.Invalid(map[string]string{"nome": "Informe o nome do concorrente (até 120 caracteres)."})
	}
	return nome, nil
}

// msgNomeRepetido é a resposta ao nome de concorrente que já existe (índice monitor_empresas_nome_uq, sem diferenciar maiúsculas).
const msgNomeRepetido = "Já existe um concorrente com este nome."

func (s *Service) CriarEmpresa(ctx context.Context, nome string) (MonitorEmpresa, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEmpresa{}, err
	}
	nome, err := nomeEmpresa(nome)
	if err != nil {
		return MonitorEmpresa{}, err
	}
	e := MonitorEmpresa{ID: uuid.Must(uuid.NewV7()), Nome: nome, Ativo: true}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO monitor_empresas (id, nome) VALUES ($1, $2)`, e.ID, nome); err != nil {
			return db.UnicaEmConflito(err, msgNomeRepetido, "monitor_empresas_nome_uq")
		}
		return audit.Log(ctx, tx, "monitor_empresa", e.ID, "criar", map[string]any{"nome": nome})
	})
	return e, err
}

func (s *Service) EditarEmpresa(ctx context.Context, id uuid.UUID, nome string, ativo bool) (MonitorEmpresa, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return MonitorEmpresa{}, err
	}
	nome, err := nomeEmpresa(nome)
	if err != nil {
		return MonitorEmpresa{}, err
	}
	e := MonitorEmpresa{ID: id, Nome: nome, Ativo: ativo}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE monitor_empresas SET nome = $2, ativo = $3 WHERE id = $1`, id, nome, ativo)
		if err != nil {
			return db.UnicaEmConflito(err, msgNomeRepetido, "monitor_empresas_nome_uq")
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Concorrente")
		}
		return audit.Log(ctx, tx, "monitor_empresa", id, "editar", map[string]any{"nome": nome, "ativo": ativo})
	})
	return e, err
}

// ---------- teto de gasto ----------

func (s *Service) Gasto(ctx context.Context) (MonitorGasto, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return MonitorGasto{}, err
	}
	var g MonitorGasto
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		g, err = gastoTx(ctx, tx)
		return err
	})
	g.LeituraIA = s.leitor != nil
	return g, err
}

func gastoTx(ctx context.Context, tx pgx.Tx) (MonitorGasto, error) {
	d := hoje()
	g := MonitorGasto{Dia: d.Format(time.DateOnly), TetoMicroUSD: tetoPadraoMicroUSD}
	err := tx.QueryRow(ctx, `SELECT teto_diario_microusd FROM monitor_config`).Scan(&g.TetoMicroUSD)
	if err != nil && err != pgx.ErrNoRows {
		return g, err
	}
	mes := br.InicioMesEm(d, br.Fuso)
	// o gasto vem do livro (monitor_gastos_ia, que sobrevive à exclusão do envio) mais a reserva das leituras em andamento (que vence
	// junto com a trava de 3 minutos)
	err = tx.QueryRow(ctx, `SELECT COALESCE(sum(custo_microusd) FILTER (WHERE lido_em >= $1), 0), COALESCE(sum(custo_microusd), 0)
		FROM monitor_gastos_ia WHERE lido_em >= $2`, d, mes).Scan(&g.HojeMicroUSD, &g.MesMicroUSD)
	if err != nil {
		return g, err
	}
	var reservado int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE(sum(reserva_microusd), 0) FROM monitor_envios WHERE lendo_desde > now() - interval '3 minutes'`).Scan(&reservado); err != nil {
		return g, err
	}
	g.HojeMicroUSD += reservado
	g.MesMicroUSD += reservado
	g.RestanteMicroUSD = max(g.TetoMicroUSD-g.HojeMicroUSD, 0)
	g.TetoAtingido = g.HojeMicroUSD >= g.TetoMicroUSD
	return g, nil
}

// DefinirTeto muda o teto diário de gasto de IA da empresa (em micro-dólares; zero desliga a leitura por IA).
func (s *Service) DefinirTeto(ctx context.Context, microUSD int64) (MonitorGasto, error) {
	if err := perms.Require(ctx, PermConfig); err != nil {
		return MonitorGasto{}, err
	}
	if microUSD < 0 || microUSD > 1_000_000_000 {
		return MonitorGasto{}, apperr.Invalid(map[string]string{"teto_diario_microusd": "O teto diário vai de zero a US$ 1.000."})
	}
	var g MonitorGasto
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if _, err = tx.Exec(ctx, `INSERT INTO monitor_config (tenant_id, teto_diario_microusd) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET teto_diario_microusd = $1, atualizado_em = now()`, microUSD); err != nil {
			return err
		}
		if err = audit.Log(ctx, tx, "monitor_config", uuid.Nil, "teto", map[string]any{"teto_diario_microusd": microUSD}); err != nil {
			return err
		}
		g, err = gastoTx(ctx, tx)
		return err
	})
	g.LeituraIA = s.leitor != nil
	return g, err
}

// ---------- envios ----------

func (s *Service) CriarEnvio(ctx context.Context, in MonitorEnvioIn) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEnvio{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return MonitorEnvio{}, err
	}
	f := apperr.Fields{}
	de, ate := num.DataMsg(f, "valido_de", in.ValidoDe, false, "Informe a data no formato AAAA-MM-DD."), num.DataMsg(f, "valido_ate", in.ValidoAte, false, "Informe a data no formato AAAA-MM-DD.")
	if de != nil && ate != nil && ate.Before(*de) {
		f.Add("valido_ate", "A validade termina antes de começar.")
	}
	texto := strings.TrimSpace(in.Texto)
	if in.Tipo == "texto" && texto == "" {
		f.Add("texto", "Cole o texto do encarte.")
	}
	if in.Tipo != "texto" {
		texto = ""
	}
	if err := f.Err(); err != nil {
		return MonitorEnvio{}, err
	}
	id := uuid.Must(uuid.NewV7())
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confere(ctx, tx, f, "empresa_id", "empresas", in.EmpresaID); err != nil || f.Err() != nil {
			if err != nil {
				return err
			}
			return f.Err()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO monitor_envios (id, empresa_id, tipo, valido_de, valido_ate, texto, criado_por, criado_por_nome)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, in.EmpresaID, in.Tipo, de, ate, texto, p.AtorID(), p.Nome); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "monitor_envio", id, "criar", map[string]any{"tipo": in.Tipo, "empresa_id": in.EmpresaID})
	})
	if err != nil {
		return MonitorEnvio{}, err
	}
	return s.Envio(ctx, id)
}

const colunasEnvio = `e.id, e.empresa_id, m.nome, e.tipo, e.status, e.valido_de, e.valido_ate, e.texto, e.linhas, e.linhas_lidas, e.linhas_gravadas,
	e.provedor, e.modelo, e.custo_microusd, e.aviso, e.criado_por_nome, e.created_at, e.gravado_em,
	(SELECT count(*) FROM monitor_envio_arquivos a WHERE a.envio_id = e.id)`

func lerEnvio(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (MonitorEnvio, error) {
	var e MonitorEnvio
	var de, ate *time.Time
	var linhas []byte
	q := `SELECT ` + colunasEnvio + ` FROM monitor_envios e JOIN monitor_empresas m ON m.id = e.empresa_id WHERE e.id = $1`
	if trava {
		q += ` FOR UPDATE OF e`
	}
	err := tx.QueryRow(ctx, q, id).Scan(&e.ID, &e.EmpresaID, &e.Empresa, &e.Tipo, &e.Status, &de, &ate, &e.Texto, &linhas, &e.LinhasLidas, &e.LinhasGravadas,
		&e.Provedor, &e.Modelo, &e.CustoMicroUSD, &e.Aviso, &e.CriadoPorNome, &e.CriadoEm, &e.GravadoEm, &e.Paginas)
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Envio")
	}
	if err != nil {
		return e, err
	}
	e.ValidoDe, e.ValidoAte = dataTexto(de), dataTexto(ate)
	e.Linhas = []MonitorLinha{}
	if !trava {
		db.DecodificarJSONOuVazio(ctx, linhas, &e.Linhas, "monitor_envios.linhas")
	} else {
		if err := db.DecodificarJSON(linhas, &e.Linhas, "monitor_envios.linhas"); err != nil {
			return e, err
		}
	}
	for i := range e.Linhas {
		if e.Linhas[i].ItemID != nil {
			// Item que sumiu fica com o nome vazio, como antes; erro de banco volta (ROB-51).
			nome, _, err := db.NomeDeComExcluidos(ctx, tx, "itens", *e.Linhas[i].ItemID)
			if err != nil {
				return e, err
			}
			e.Linhas[i].ItemNome = nome
		}
	}
	err = anexo.PreencherFotos(ctx, tx, e.Linhas, func(l *MonitorLinha) (uuid.UUID, **uuid.UUID) {
		if l.ItemID == nil {
			return uuid.Nil, &l.FotoID
		}
		return *l.ItemID, &l.FotoID
	})
	return e, err
}

func (s *Service) Envio(ctx context.Context, id uuid.UUID) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return MonitorEnvio{}, err
	}
	var e MonitorEnvio
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		e, err = lerEnvio(ctx, tx, id, false)
		return err
	})
	return e, err
}

func (s *Service) ListarEnvios(ctx context.Context, empresa uuid.UUID, page, perPage int) (MonitorEnviosPagina, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return MonitorEnviosPagina{}, err
	}
	jan := db.NovaJanela(page, perPage, 25, 100)
	page, perPage = jan.Page, jan.Per
	out := MonitorEnviosPagina{Items: []MonitorEnvioResumo{}, Page: page, PerPage: perPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// rascunho que nunca gastou nada (aberto e abandonado) não aparece
		onde, args := `WHERE (e.status <> 'rascunho' OR e.custo_microusd > 0)`, []any{}
		if empresa != uuid.Nil {
			onde, args = `WHERE (e.status <> 'rascunho' OR e.custo_microusd > 0) AND e.empresa_id = $1`, []any{empresa}
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM monitor_envios e `+onde, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, `SELECT e.id, m.nome, e.tipo, e.status, (SELECT count(*) FROM monitor_envio_arquivos a WHERE a.envio_id = e.id),
			e.linhas_lidas, e.linhas_gravadas, e.custo_microusd, e.criado_por_nome, e.created_at
			FROM monitor_envios e JOIN monitor_empresas m ON m.id = e.empresa_id `+onde+
			` ORDER BY e.created_at DESC, e.id DESC`+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		if out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MonitorEnvioResumo]); err != nil {
			return err
		}
		d := hoje()
		mes := br.InicioMesEm(d, br.Fuso)
		return tx.QueryRow(ctx, `SELECT count(*), COALESCE(sum(linhas_gravadas), 0), COALESCE(sum(GREATEST(linhas_lidas - linhas_gravadas, 0)) FILTER (WHERE status IN ('gravado', 'descartado')), 0),
			COALESCE(sum(custo_microusd), 0) FROM monitor_envios WHERE created_at >= $1 AND status <> 'rascunho'`, mes).
			Scan(&out.EnviosMes, &out.PrecosMes, &out.DescartadosMes, &out.GastoMesMicroUSD)
	})
	return out, err
}

// tiposAceitos são os formatos de página que o monitor aceita (conferidos pelo conteúdo, não pelo nome do arquivo).
var tiposAceitos = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "application/pdf": ".pdf"}

// AnexarPagina guarda uma página (imagem ou PDF) de um envio ainda em rascunho.
func (s *Service) AnexarPagina(ctx context.Context, envioID uuid.UUID, nome string, dados []byte) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEnvio{}, err
	}
	if s.arquivos == nil {
		return MonitorEnvio{}, apperr.Conflict("O armazenamento de arquivos não está disponível.")
	}
	if len(dados) == 0 || len(dados) > maxArquivo {
		return MonitorEnvio{}, apperr.Invalid(map[string]string{"arquivo": "A página precisa ter até 8 MB."})
	}
	mime := strings.SplitN(http.DetectContentType(dados), ";", 2)[0]
	ext, ok := tiposAceitos[mime]
	if !ok {
		return MonitorEnvio{}, apperr.Invalid(map[string]string{"arquivo": "Envie uma foto (JPG, PNG, WebP) ou um PDF."})
	}
	var chave string
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "monitor_envio", envioID, "pagina_anexada", nil)
			}
		}()
		e, err := lerEnvio(ctx, tx, envioID, true)
		if err != nil {
			return err
		}
		if e.Status != "rascunho" || e.Tipo == "texto" || e.Tipo == "manual" {
			return apperr.Conflict("Este envio não recebe páginas.")
		}
		if e.Paginas >= maxPaginas {
			return apperr.Conflict("Um envio tem no máximo 8 páginas.")
		}
		var tid uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT app_tenant()`).Scan(&tid); err != nil {
			return err
		}
		chave = "precos-concorrentes/" + tid.String() + "/" + envioID.String() + "/" + uuid.NewString() + ext
		if err := s.arquivos.Put(ctx, chave, dados); err != nil {
			return err
		}
		if len([]rune(nome)) > 120 {
			nome = string([]rune(nome)[:120])
		}
		_, err = tx.Exec(ctx, `INSERT INTO monitor_envio_arquivos (envio_id, ordem, nome, mime, tamanho, chave) VALUES ($1, $2, $3, $4, $5, $6)`,
			envioID, e.Paginas+1, nome, mime, len(dados), chave)
		return err
	})
	if err != nil {
		storage.Remover(ctx, s.arquivos, chave, "concorrentes.envio.descartar_pagina")
		return MonitorEnvio{}, err
	}
	return s.Envio(ctx, envioID)
}

// Pagina devolve o arquivo de uma página (para «Ver o encarte»).
func (s *Service) Pagina(ctx context.Context, envioID uuid.UUID, ordem int) (dados []byte, mime string, err error) {
	if err = perms.Require(ctx, PermVer); err != nil {
		return
	}
	var chave string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT chave, mime FROM monitor_envio_arquivos WHERE envio_id = $1 AND ordem = $2`, envioID, ordem).Scan(&chave, &mime)
		if e == pgx.ErrNoRows {
			return apperr.NotFound("Página")
		}
		return e
	})
	if err != nil {
		return
	}
	dados, err = s.arquivos.Get(ctx, chave)
	return
}

func (s *Service) carregarAnexos(ctx context.Context, envioID uuid.UUID) ([]anexoArq, error) {
	var out []anexoArq
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave, mime FROM monitor_envio_arquivos WHERE envio_id = $1 ORDER BY ordem`, envioID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[anexoArq])
		return err
	})
	return out, err
}

type anexoArq struct{ Chave, Mime string }

// Descartar encerra um envio sem gravar preço (o custo da leitura fica registrado).
func (s *Service) Descartar(ctx context.Context, id uuid.UUID) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEnvio{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := lerEnvio(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if e.Status == "gravado" || e.Status == "descartado" {
			return apperr.Conflict("Este envio já foi encerrado.")
		}
		if _, err := tx.Exec(ctx, `UPDATE monitor_envios SET status = 'descartado', linhas = '[]' WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "monitor_envio", id, "descartar", nil)
	})
	if err != nil {
		return MonitorEnvio{}, err
	}
	return s.Envio(ctx, id)
}

// Excluir apaga um envio e os preços que ele gravou (e as páginas guardadas).
func (s *Service) Excluir(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermExcluir); err != nil {
		return err
	}
	var chaves []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := lerEnvio(ctx, tx, id, true); err != nil {
			return err
		}
		var lendo bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(lendo_desde > now() - interval '3 minutes', false) FROM monitor_envios WHERE id = $1`, id).Scan(&lendo); err != nil {
			return err
		}
		if lendo {
			return apperr.Conflict("Este encarte está sendo lido. Aguarde alguns segundos para excluir.")
		}
		rows, err := tx.Query(ctx, `SELECT chave FROM monitor_envio_arquivos WHERE envio_id = $1`, id)
		if err != nil {
			return err
		}
		if chaves, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM monitor_envios WHERE id = $1`, id); err != nil {
			return err
		}
		// produtos que ficaram sem nenhum preço e sem ligação saem junto
		if _, err := tx.Exec(ctx, `DELETE FROM monitor_produtos p WHERE p.item_id IS NULL AND NOT EXISTS (SELECT 1 FROM monitor_precos x WHERE x.produto_id = p.id)`); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "monitor_envio", id, "excluir", nil)
	})
	if err == nil && s.arquivos != nil {
		for _, c := range chaves {
			storage.Remover(ctx, s.arquivos, c, "concorrentes.envio.excluir")
		}
	}
	return err
}
