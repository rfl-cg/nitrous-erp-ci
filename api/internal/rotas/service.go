package rotas

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Service é o módulo de rotas de visita. O HTTP e o MCP chamam estes mesmos métodos.
type Service struct {
	db       *db.DB
	mapas    Mapas
	tilesURL string
	pmtiles  string
	st       storage.Storage
	agora    func() time.Time
	curvas   cacheCurvaMapa // CRM-G06: curva ABC por empresa, por alguns minutos
	// classesABCClientes calcula a curva ABC de clientes do relatório; injetada pelo app.go porque relatorios importa rotas (relatórios do funil do CRM).
	classesABCClientes func(ctx context.Context, tx pgx.Tx, de, ate string) (map[uuid.UUID]string, error)
	msg                *mensageria.Service // CRM-G04: a fila de WhatsApp do passo de mensagem das cadências (nil: o envio não é oferecido)
}

func New(d *db.DB, m Mapas, tilesURL string) *Service {
	return &Service{db: d, mapas: m, tilesURL: tilesURL, agora: time.Now}
}

// ComArquivos liga o armazenamento das fotos de fachada.
func (s *Service) ComArquivos(st storage.Storage) *Service { s.st = st; return s }

// ComClassesABC liga a curva ABC de clientes do relatório (relatorios.ClassesABCClientes) ao mapa da carteira do CRM (G06).
func (s *Service) ComClassesABC(f func(ctx context.Context, tx pgx.Tx, de, ate string) (map[uuid.UUID]string, error)) *Service {
	s.classesABCClientes = f
	return s
}

// ComPMTiles informa o arquivo PMTiles do mapa vetorial (MAPA-01); vazio mantém o mapa raster.
func (s *Service) ComPMTiles(url string) *Service { s.pmtiles = url; return s }

// Mapas devolve o serviço de mapas em uso (os testes fixam coordenadas no falso).
func (s *Service) Mapas() Mapas { return s.mapas }

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds (DUP-67); mensagens, o texto de cada um.
var (
	entidades = db.Tipos{"lojas": db.Lojas, "clientes": db.Clientes, "funcionarios": db.Funcionarios}
	mensagens = map[string]string{"lojas": "Loja inválida.", "clientes": "Cliente inválido ou excluído.", "funcionarios": "Vendedor inválido."}
)

// confere verifica (com RLS ativo) se os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, mensagens[tipo], ids...)
}

// vendedorDoPrincipal acha o funcionário (vendedor) ligado à conta de quem chama.
func vendedorDoPrincipal(ctx context.Context, tx pgx.Tx) (uuid.UUID, string, error) {
	if authctx.Atual(ctx).DonoID() == uuid.Nil {
		return uuid.Nil, "", apperr.Forbidden("A rota de visitas exige um cadastro de funcionário vinculado à conta.")
	}
	id, ok, err := acesso.FuncionarioDoPrincipal(ctx, tx)
	if err != nil {
		return uuid.Nil, "", err
	}
	if !ok {
		return uuid.Nil, "", apperr.Forbidden("Sua conta não está vinculada a um funcionário. Solicite ao administrador que vincule o seu cadastro de funcionário a este acesso.")
	}
	// o helper devolve só o id; o nome é a leitura da própria ficha (mesma empresa, mesmo tx)
	nome, err := nomeVendedor(ctx, tx, id)
	if err != nil {
		return uuid.Nil, "", err
	}
	return id, nome, nil
}

// ---------- Configuração ----------

func (s *Service) lerConfig(ctx context.Context, tx pgx.Tx) (ConfigRotasVisita, error) {
	// leitura pura: sem linha da empresa valem os padrões da migration (a linha nasce em SalvarConfig)
	c := ConfigRotasVisita{TilesURL: s.tilesURL, PMTilesURL: s.pmtiles, Atribuicao: atribuicao, RaioPadraoM: 150, PrecisaoMaxM: 100, VisitaCurtaMin: 5,
		Checklist: []string{"Conferiu a gôndola e o estoque do cliente", "Apresentou os produtos e as promoções", "Recolheu boleto ou comprovante"}}
	err := tx.QueryRow(ctx, `SELECT raio_padrao_m, precisao_max_m, checklist, visita_curta_min FROM rotas_visita_config`).Scan(&c.RaioPadraoM, &c.PrecisaoMaxM, &c.Checklist, &c.VisitaCurtaMin)
	if err == pgx.ErrNoRows {
		err = nil
	}
	if c.Checklist == nil {
		c.Checklist = []string{}
	}
	return c, err
}

func (s *Service) LerConfig(ctx context.Context) (ConfigRotasVisita, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return ConfigRotasVisita{}, err
	}
	var out ConfigRotasVisita
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { out, err = s.lerConfig(ctx, tx); return })
	return out, err
}

func (s *Service) SalvarConfig(ctx context.Context, in ConfigRotasVisitaInput) (ConfigRotasVisita, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return ConfigRotasVisita{}, err
	}
	f := apperr.Fields{}
	itens := []string{}
	for _, t := range in.Checklist {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if len([]rune(t)) > 80 {
			f.Add("checklist", "Cada item pode ter até 80 caracteres.")
		}
		itens = append(itens, t)
	}
	if err := f.Err(); err != nil {
		return ConfigRotasVisita{}, err
	}
	var out ConfigRotasVisita
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_config (tenant_id, raio_padrao_m, precisao_max_m, checklist, visita_curta_min) VALUES (app_tenant(), $1, $2, $3, coalesce($4::int, 5))
			ON CONFLICT (tenant_id) DO UPDATE SET raio_padrao_m = $1, precisao_max_m = $2, checklist = $3, visita_curta_min = coalesce($4::int, rotas_visita_config.visita_curta_min), updated_at = now()`, in.RaioPadraoM, in.PrecisaoMaxM, itens, in.VisitaCurtaMin); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "rotas_visita_config", authctx.Atual(ctx).TenantID, "editar", map[string]any{"raio_padrao_m": in.RaioPadraoM, "precisao_max_m": in.PrecisaoMaxM}); err != nil {
			return err
		}
		var err error
		out, err = s.lerConfig(ctx, tx)
		return err
	})
	return out, err
}

// ---------- Âncora (o ponto do cliente) ----------

func lerAncora(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID, raioPadrao int) (*AncoraCliente, error) {
	var a AncoraCliente
	err := tx.QueryRow(ctx, `SELECT a.pessoa_id, a.lat::float8, a.lng::float8, a.origem, a.raio_m, coalesce(a.raio_m, $2), a.updated_at FROM cliente_ancoras a WHERE a.pessoa_id = $1`, pessoa, raioPadrao).
		Scan(&a.ClienteID, &a.Lat, &a.Lng, &a.Origem, &a.RaioM, &a.RaioEfetivoM, &a.AtualizadoEm)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &a, err
}

func gravarAncora(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID, p Ponto, origem string, raio *int, hash string) error {
	_, err := tx.Exec(ctx, `INSERT INTO cliente_ancoras (tenant_id, pessoa_id, lat, lng, origem, raio_m, endereco_hash, updated_by)
		VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, pessoa_id) DO UPDATE SET lat = $2, lng = $3, origem = $4, raio_m = $5, endereco_hash = $6, updated_by = $7, updated_at = now()`,
		pessoa, p.Lat, p.Lng, origem, raio, hash, num.UUIDOuNil(authctx.Atual(ctx).AtorID()))
	return err
}

// SalvarAncora marca o ponto do cliente à mão (o gestor corrige o mapa) e, se quiser, o raio próprio dele.
func (s *Service) SalvarAncora(ctx context.Context, cliente uuid.UUID, in AncoraInput) (AncoraCliente, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return AncoraCliente{}, err
	}
	if !(Ponto{in.Lat, in.Lng}).valido() {
		return AncoraCliente{}, apperr.Invalid(map[string]string{"lat": "Informe um ponto válido no mapa."})
	}
	var out AncoraCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "cliente_id", "clientes", cliente); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return apperr.NotFound("Cliente")
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		_, hash, _ := enderecoDe(ctx, tx, cliente)
		if err := gravarAncora(ctx, tx, cliente, Ponto{in.Lat, in.Lng}, "manual", in.RaioM, hash); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cliente_ancora", cliente, "editar", map[string]any{"origem": "manual", "raio_m": in.RaioM}); err != nil {
			return err
		}
		a, err := lerAncora(ctx, tx, cliente, cfg.RaioPadraoM)
		if a != nil {
			out = *a
		}
		return err
	})
	return out, err
}

// RemoverAncora tira o ponto do cliente (volta a ser «sem ponto»: a próxima geocodificação tenta de novo).
func (s *Service) RemoverAncora(ctx context.Context, cliente uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM cliente_ancoras WHERE pessoa_id = $1`, cliente)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Ponto do cliente")
		}
		return audit.Log(ctx, tx, "cliente_ancora", cliente, "excluir", nil)
	})
}

// enderecoDe monta o texto do endereço principal do cliente e o hash dele (vazio se não há logradouro ou cidade).
func enderecoDe(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) (texto, hash string, ok bool) {
	e, achou, err := endereco.Principal(ctx, tx, pessoa)
	if err != nil || !achou {
		return "", "", false
	}
	if strings.TrimSpace(e.Logradouro) == "" || strings.TrimSpace(e.Cidade) == "" {
		return "", "", false
	}
	texto, ok = TextoEndereco(e.Logradouro, e.Numero, e.Bairro, e.Cidade, e.UF)
	return texto, hashEndereco(texto), ok
}

// TextoEndereco monta o texto que vai ao serviço de mapas (e ao cache). Sem logradouro ou cidade não há o que procurar.
func TextoEndereco(logr, num, bairro, cidade, uf string) (string, bool) {
	if strings.TrimSpace(logr) == "" || strings.TrimSpace(cidade) == "" {
		return "", false
	}
	partes := []string{}
	if n := strings.TrimSpace(num); n != "" && !strings.EqualFold(n, "s/n") {
		partes = append(partes, strings.TrimSpace(logr)+", "+n)
	} else {
		partes = append(partes, strings.TrimSpace(logr))
	}
	for _, p := range []string{bairro, cidade, uf} {
		if p = strings.TrimSpace(p); p != "" {
			partes = append(partes, p)
		}
	}
	return strings.Join(partes, ", ") + ", Brasil", true
}

func hashEndereco(endereco string) string {
	norm := strings.ToLower(texto.Espacos(endereco))
	return token.HashHex(norm)
}

// PontoDoEndereco acha o ponto de um texto de endereço (de TextoEndereco), com o mesmo cache de cada endereço da geocodificação dos
// clientes: o serviço de mapas é consultado uma vez por endereço (achou ou não). Erro do serviço não vai para o cache. Quem chama
// confere a permissão.
func (s *Service) PontoDoEndereco(ctx context.Context, texto string) (Ponto, bool, error) {
	if strings.TrimSpace(texto) == "" {
		return Ponto{}, false, nil
	}
	hash := hashEndereco(texto)
	var achou, tem bool
	var ponto Ponto
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lat, lng *float64
		switch err := tx.QueryRow(ctx, `SELECT achou, lat::float8, lng::float8 FROM geocodificacoes WHERE hash = $1`, hash).Scan(&achou, &lat, &lng); err {
		case nil:
			tem = true
			if achou {
				ponto = Ponto{*lat, *lng}
			}
		case pgx.ErrNoRows:
		default:
			return err
		}
		return nil
	})
	if err != nil || tem {
		return ponto, achou, err
	}
	p, achou, err := s.mapas.Geocodificar(ctx, texto)
	if err != nil {
		return Ponto{}, false, err
	}
	if achou && !p.valido() {
		achou = false
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if achou {
			_, err := tx.Exec(ctx, `INSERT INTO geocodificacoes (tenant_id, hash, achou, lat, lng, provedor) VALUES (app_tenant(), $1, true, $2, $3, 'osm')
				ON CONFLICT (tenant_id, hash) DO UPDATE SET achou = true, lat = $2, lng = $3, provedor = 'osm', consultado_em = now()`, hash, p.Lat, p.Lng)
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO geocodificacoes (tenant_id, hash, achou, provedor) VALUES (app_tenant(), $1, false, 'osm')
			ON CONFLICT (tenant_id, hash) DO UPDATE SET achou = false, lat = NULL, lng = NULL, provedor = 'osm', consultado_em = now()`, hash)
		return err
	})
	if err != nil { // o serviço respondeu: o ponto vale mesmo que o cache não tenha gravado
		slog.WarnContext(ctx, "geocodificação: não foi possível gravar o cache", "erro", err)
	}
	if !achou {
		return Ponto{}, false, nil
	}
	return p, true, nil
}

// PontoEmCache lê só o cache de geocodificação (sem rede). tem=false: o endereço nunca foi consultado.
func (s *Service) PontoEmCache(ctx context.Context, texto string) (p Ponto, achou, tem bool, err error) {
	if strings.TrimSpace(texto) == "" {
		return Ponto{}, false, true, nil
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lat, lng *float64
		switch e := tx.QueryRow(ctx, `SELECT achou, lat::float8, lng::float8 FROM geocodificacoes WHERE hash = $1`, hashEndereco(texto)).Scan(&achou, &lat, &lng); e {
		case nil:
			tem = true
			if achou {
				p = Ponto{*lat, *lng}
			}
		case pgx.ErrNoRows:
		default:
			return e
		}
		return nil
	})
	return p, achou, tem, err
}

// OtimizarPontos devolve a melhor ordem dos pontos, partindo do primeiro. Se o serviço de rotas falha, cai no vizinho mais próximo.
func (s *Service) OtimizarPontos(ctx context.Context, pontos []Ponto) Otimizada {
	if len(pontos) > 1 {
		if o, err := s.mapas.Otimizar(ctx, pontos); err == nil && len(o.Ordem) == len(pontos) && o.Ordem[0] == 0 {
			return o
		}
	}
	ordem, km, min := ordemPorProximidade(pontos)
	return Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}
}

// DadosDoMapa devolve o modelo do endereço das peças do mapa e o crédito que deve aparecer sobre ele.
func (s *Service) DadosDoMapa() (tilesURL, atrib string) { return s.tilesURL, atribuicao }

// PMTilesDoMapa devolve o endereço do arquivo PMTiles do mapa vetorial (MAPA-01); vazio = só as peças raster.
func (s *Service) PMTilesDoMapa() string { return s.pmtiles }

// GeocodificarClientes acha o ponto dos clientes pelo endereço (Nominatim, com cache de cada endereço) e grava como âncora
// «geocodificada». Nunca mexe no ponto que o gestor marcou (manual) ou que veio de um check-in.
func (s *Service) GeocodificarClientes(ctx context.Context, in GeocodificarInput) (GeocodificarSaida, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return GeocodificarSaida{}, err
	}
	out := GeocodificarSaida{Resultados: []ResultadoGeocodificacao{}}
	var cfg ConfigRotasVisita
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "cliente_ids", "clientes", in.ClienteIDs...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		var err error
		cfg, err = s.lerConfig(ctx, tx)
		return err
	})
	if err != nil {
		return out, err
	}
	vistos := map[uuid.UUID]bool{}
	// uma linha para o lote (cada cliente é gravado na própria transação), também quando o lote para no meio
	localizados := 0
	defer func() {
		if localizados == 0 {
			return
		}
		// o pedido pode ter sido cancelado no meio do lote: o que já foi gravado continua registrado
		semCorte := context.WithoutCancel(ctx)
		_ = s.db.TxRegistrando(semCorte, "rotas.registrar_geocodificacao", func(tx pgx.Tx) error {
			return audit.Log(semCorte, tx, "cliente_ancora", authctx.Atual(semCorte).TenantID, "geocodificados", map[string]any{"quantidade": localizados})
		})
	}()
	for _, id := range in.ClienteIDs {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		r, err := s.geocodificarUm(ctx, id, cfg.RaioPadraoM)
		if err != nil {
			return out, err
		}
		if r.Situacao == "ok" {
			localizados++
		}
		out.Resultados = append(out.Resultados, r)
	}
	return out, nil
}

func (s *Service) geocodificarUm(ctx context.Context, id uuid.UUID, raioPadrao int) (ResultadoGeocodificacao, error) {
	r := ResultadoGeocodificacao{ClienteID: id}
	var texto, hash string
	var temEnd, achouCache, cacheTem bool
	var ponto Ponto
	// 1) lê o que o cache e a âncora já sabem (nenhuma chamada de rede dentro da transação)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		a, err := lerAncora(ctx, tx, id, raioPadrao)
		if err != nil {
			return err
		}
		texto, hash, temEnd = enderecoDe(ctx, tx, id)
		if a != nil && (a.Origem != "geocodificada" || !temEnd) {
			r.Situacao, r.Ancora = "ja_tinha", a
			return nil
		}
		if !temEnd {
			r.Situacao = "sem_endereco"
			return nil
		}
		if a != nil {
			var hAtual string
			if err := tx.QueryRow(ctx, `SELECT endereco_hash FROM cliente_ancoras WHERE pessoa_id = $1`, id).Scan(&hAtual); err != nil {
				return err
			}
			if hAtual == hash {
				r.Situacao, r.Ancora = "ja_tinha", a
				return nil
			}
		}
		var lat, lng *float64
		err = tx.QueryRow(ctx, `SELECT achou, lat::float8, lng::float8 FROM geocodificacoes WHERE hash = $1`, hash).Scan(&achouCache, &lat, &lng)
		switch err {
		case nil:
			cacheTem = true
			if achouCache {
				ponto = Ponto{*lat, *lng}
			}
		case pgx.ErrNoRows:
		default:
			return err
		}
		return nil
	})
	if err != nil || r.Situacao != "" {
		return r, err
	}
	// 2) sem cache, pergunta ao serviço de mapas (fora da transação; ele respeita 1 consulta por segundo)
	provedor := "cache"
	if !cacheTem {
		p, achou, gerr := s.mapas.Geocodificar(ctx, texto)
		if gerr != nil {
			r.Situacao = "erro" // fora do ar: não guarda no cache, para tentar de novo depois
			return r, nil
		}
		cacheTem, achouCache, ponto, provedor = false, achou, p, "osm"
		if achou && !p.valido() {
			achouCache = false
		}
	}
	// 3) grava o cache (achou ou não) e a âncora
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if !cacheTem {
			if achouCache {
				_, err := tx.Exec(ctx, `INSERT INTO geocodificacoes (tenant_id, hash, achou, lat, lng, provedor) VALUES (app_tenant(), $1, true, $2, $3, $4)
					ON CONFLICT (tenant_id, hash) DO UPDATE SET achou = true, lat = $2, lng = $3, provedor = $4, consultado_em = now()`, hash, ponto.Lat, ponto.Lng, provedor)
				if err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `INSERT INTO geocodificacoes (tenant_id, hash, achou, provedor) VALUES (app_tenant(), $1, false, $2)
					ON CONFLICT (tenant_id, hash) DO UPDATE SET achou = false, lat = NULL, lng = NULL, provedor = $2, consultado_em = now()`, hash, provedor); err != nil {
				return err
			}
		}
		if !achouCache {
			r.Situacao = "nao_achou"
			return nil
		}
		if err := gravarAncora(ctx, tx, id, ponto, "geocodificada", nil, hash); err != nil {
			return err
		}
		a, err := lerAncora(ctx, tx, id, raioPadrao)
		r.Situacao, r.Ancora, r.DoCache = "ok", a, provedor == "cache"
		return err
	})
	return r, err
}

func (p Ponto) String() string { return fmt.Sprintf("%.6f,%.6f", p.Lat, p.Lng) }

// nomeVendedor lê o nome da ficha do funcionário (na transação da empresa; quem chama já conferiu o id).
func nomeVendedor(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var nome string
	err := tx.QueryRow(ctx, `SELECT nome FROM funcionarios WHERE id = $1`, id).Scan(&nome)
	return nome, err
}
