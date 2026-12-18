package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// MDF-e (modelo 58) da carga de entrega (MDFE-01). O service fica aqui, no módulo Fiscal, e reaproveita o que a NF-e já tem:
// o A1 do cofre (CertificadoDaLoja), a numeração por série (fiscal_numeracoes, modelo 58), a configuração da loja (lerConfig), o
// cliente SEFAZ (sefaz.Cliente) e o toolkit do DANFE para o DAMDFE. Só homologação: a produção está travada no motor
// (sefaz.ErrMDFeProducaoBloqueada) e aqui o ambiente é sempre 2.

const (
	mdfeAmbiente = 2
	mdfeSerie    = 1
	// mdfePrazoCancelamento: o evento de cancelamento só é aceito até 24 h depois da autorização (MOC 3.00b, §6.1.1, regra K04).
	mdfePrazoCancelamento = 24 * time.Hour
)

// clienteMDFe é o que o service usa do motor (sefaz.Cliente na emissão real; mdfeSimulado em demonstração e E2E).
type clienteMDFe interface {
	AutorizarMDFe(ctx context.Context, xml []byte, chave string) (sefaz.RetornoMDFe, error)
	ConsultarMDFe(ctx context.Context, chave string) (sefaz.RetornoMDFe, error)
	NaoEncerradosMDFe(ctx context.Context, cnpj string) (sefaz.RetornoMDFe, []string, error)
	EventoMDFe(ctx context.Context, v sefaz.EventoMDFe) (sefaz.RetornoMDFe, error)
	Close()
}

// MDFeVeiculo é o veículo do cadastro de veículos de entrega (ENT-02, entrega_veiculos) com os dados fiscais do manifesto.
// O cadastro e a edição são os de Vendas › Auxiliares › Veículos de entrega; aqui só se lê.
type MDFeVeiculo struct {
	ID             uuid.UUID  `json:"id"`
	Placa          string     `json:"placa"`
	Descricao      string     `json:"descricao"`
	UF             string     `json:"uf"`
	RENAVAM        string     `json:"renavam"`
	RNTRC          string     `json:"rntrc"`
	TaraKG         int        `json:"tara_kg"`
	CapacidadeKG   int        `json:"capacidade_kg"`
	CapacidadeM3   int        `json:"capacidade_m3"`
	TipoRodado     string     `json:"tipo_rodado"`
	TipoCarroceria string     `json:"tipo_carroceria"`
	Reboque        bool       `json:"reboque"`
	EntregadorID   *uuid.UUID `json:"entregador_id"`
	CondutorNome   string     `json:"condutor_nome" doc:"Entregador padrão do veículo (condutor do manifesto)"`
	CondutorCPF    string     `json:"condutor_cpf"`
	FiscalOK       bool       `json:"fiscal_ok" doc:"Tem os dados fiscais mínimos (tara e capacidade) para tração"`
}

// MDFeCondutor é o motorista do manifesto.
type MDFeCondutor struct {
	Nome string `json:"nome"`
	CPF  string `json:"cpf"`
}

// MDFeNotaCarga é uma NF-e autorizada da carga, com o município onde a entrega acontece.
type MDFeNotaCarga struct {
	NotaID          uuid.UUID `json:"nota_id"`
	Numero          int64     `json:"numero"`
	Chave           string    `json:"chave"`
	Destinatario    string    `json:"destinatario"`
	MunicipioCodigo string    `json:"municipio_codigo"`
	Municipio       string    `json:"municipio"`
	UF              string    `json:"uf"`
	Valor           string    `json:"valor"`
}

// MDFePreparo é o que a tela «Emitir MDF-e» mostra antes de enviar: as NF-e da carga e os padrões.
type MDFePreparo struct {
	EntregaID     uuid.UUID       `json:"entrega_id" doc:"Id da carga de entrega (a mesma do ENT-02)"`
	EntregaNumero int64           `json:"entrega_numero"`
	Notas         []MDFeNotaCarga `json:"notas"`
	Pendencias    []string        `json:"pendencias" doc:"O que impede de emitir (venda sem NF-e autorizada, município sem código IBGE, loja sem dados fiscais…)"`
	UFInicio      string          `json:"uf_inicio"`
	UFFim         string          `json:"uf_fim"`
	Percurso      []string        `json:"percurso_ufs" doc:"Sugestão das UFs do percurso entre a de início e a final (caminho mais curto por UFs vizinhas, passando pelas UFs das entregas); pode ser editada"`
	VeiculoID     *uuid.UUID      `json:"veiculo_id,omitempty" doc:"Veículo da carga (ENT-02), padrão da emissão"`
	ValorCarga    string          `json:"valor_carga"`
	PesoKG        string          `json:"peso_kg" doc:"Soma do peso bruto cadastrado nos itens; 0 quando nenhum item tem peso"`
	CondutorNome  string          `json:"condutor_nome"`
	CondutorCPF   string          `json:"condutor_cpf"`
	Veiculos      []MDFeVeiculo   `json:"veiculos"`
	Ambiente      int             `json:"ambiente" doc:"Sempre 2 (homologação) nesta versão"`
	MDFeAtivo     *uuid.UUID      `json:"mdfe_ativo,omitempty" doc:"MDF-e pendente ou autorizado da carga, se houver"`
}

// MDFeEmitirInput é o pedido de emissão do manifesto de uma carga.
type MDFeEmitirInput struct {
	EntregaID      uuid.UUID   `json:"entrega_id" doc:"Id da carga de entrega (a mesma do ENT-02)"`
	VeiculoID      *uuid.UUID  `json:"veiculo_id,omitempty" required:"false" doc:"Veículo de tração; vazio usa o veículo da carga (ENT-02)"`
	PercursoUFs    []string    `json:"percurso_ufs,omitempty" required:"false" maxItems:"25" doc:"UFs do percurso entre a de início e a final, em ordem, cada uma vizinha da anterior; vazio usa o caminho mais curto"`
	ReboqueIDs     []uuid.UUID `json:"reboque_ids,omitempty" required:"false" maxItems:"3" doc:"Ids de veículos de entrega marcados como reboque (até 3)"`
	FuncionarioID  *uuid.UUID  `json:"funcionario_id,omitempty" required:"false" doc:"Condutor do cadastro de funcionários (precisa de CPF); vazio usa o entregador padrão do veículo e, sem ele, o da carga"`
	CondutorNome   string      `json:"condutor_nome,omitempty" required:"false" maxLength:"60" doc:"Condutor avulso: nome e CPF juntos, no lugar do funcionário"`
	CondutorCPF    string      `json:"condutor_cpf,omitempty" required:"false" doc:"CPF do condutor avulso (junto com o nome)"`
	PesoKG         string      `json:"peso_kg,omitempty" required:"false" doc:"Peso total da carga em kg; vazio usa o peso dos itens"`
	UFFim          string      `json:"uf_fim,omitempty" required:"false" maxLength:"2" doc:"UF final do percurso; vazio usa a UF da última entrega"`
	Lacres         []string    `json:"lacres,omitempty" required:"false" maxItems:"20" doc:"Números dos lacres do veículo"`
	Complementares string      `json:"informacoes_complementares,omitempty" required:"false" maxLength:"2000" doc:"Texto livre do manifesto (infCpl)"`
}

// MDFeItem é uma NF-e do manifesto.
type MDFeItem struct {
	NotaID          *uuid.UUID `json:"nota_id,omitempty"`
	Chave           string     `json:"chave"`
	MunicipioCodigo string     `json:"municipio_codigo"`
	Municipio       string     `json:"municipio"`
	UF              string     `json:"uf"`
	Valor           string     `json:"valor"`
}

// MDFeEventoRegistro é um evento do manifesto.
type MDFeEventoRegistro struct {
	ID        uuid.UUID      `json:"id"`
	Tipo      string         `json:"tipo" enum:"110111,110112,110114" doc:"110111 cancelamento, 110112 encerramento, 110114 inclusão de condutor"`
	Sequencia int            `json:"sequencia"`
	Aceito    bool           `json:"aceito"`
	CStat     *int           `json:"cstat,omitempty"`
	Motivo    string         `json:"motivo"`
	Protocolo string         `json:"protocolo,omitempty"`
	Dados     map[string]any `json:"dados"`
	CriadoEm  time.Time      `json:"criado_em"`
}

// MDFeDocumento é o manifesto.
type MDFeDocumento struct {
	ID                    uuid.UUID            `json:"id"`
	LojaID                uuid.UUID            `json:"loja_id"`
	EntregaID             *uuid.UUID           `json:"entrega_id,omitempty"`
	EntregaNumero         *int64               `json:"entrega_numero,omitempty"`
	Serie                 int                  `json:"serie"`
	Numero                int64                `json:"numero"`
	Ambiente              int                  `json:"ambiente"`
	Status                string               `json:"status" enum:"pendente,autorizado,rejeitado,encerrado,cancelado"`
	Chave                 string               `json:"chave,omitempty"`
	CStat                 *int                 `json:"cstat,omitempty"`
	Motivo                string               `json:"motivo"`
	Protocolo             string               `json:"protocolo,omitempty"`
	ProtocoloEncerramento string               `json:"protocolo_encerramento,omitempty"`
	ProtocoloCancelamento string               `json:"protocolo_cancelamento,omitempty"`
	UFInicio              string               `json:"uf_inicio"`
	UFFim                 string               `json:"uf_fim"`
	Placa                 string               `json:"placa"`
	Reboques              []string             `json:"reboques"`
	Condutores            []MDFeCondutor       `json:"condutores"`
	Lacres                []string             `json:"lacres"`
	PesoKG                string               `json:"peso_kg"`
	ValorCarga            string               `json:"valor_carga"`
	QtdNFe                int                  `json:"qtd_nfe"`
	Simulado              bool                 `json:"simulado" doc:"Emitido pelo emissor simulado: sem valor fiscal"`
	Emissao               time.Time            `json:"emissao"`
	AutorizadoEm          *time.Time           `json:"autorizado_em,omitempty"`
	EncerradoEm           *time.Time           `json:"encerrado_em,omitempty"`
	CanceladoEm           *time.Time           `json:"cancelado_em,omitempty"`
	PodeCancelarAte       *time.Time           `json:"pode_cancelar_ate,omitempty"`
	Itens                 []MDFeItem           `json:"itens,omitempty"`
	Eventos               []MDFeEventoRegistro `json:"eventos,omitempty"`
}

// MDFeEncerrarInput informa onde a viagem terminou. Vazio usa o município e a UF da última entrega do manifesto.
type MDFeEncerrarInput struct {
	UF              string `json:"uf,omitempty" required:"false" maxLength:"2"`
	MunicipioCodigo string `json:"municipio_codigo,omitempty" required:"false" maxLength:"7"`
}

// MDFeCondutorInput inclui um condutor no manifesto autorizado (evento 110114).
type MDFeCondutorInput struct {
	FuncionarioID *uuid.UUID `json:"funcionario_id,omitempty" required:"false"`
	Nome          string     `json:"nome,omitempty" required:"false" maxLength:"60"`
	CPF           string     `json:"cpf,omitempty" required:"false"`
}

// MDFeFiltro lista os manifestos.
type MDFeFiltro struct {
	LojaID    string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Status    string `query:"status" enum:"pendente,autorizado,rejeitado,encerrado,cancelado,"`
	EntregaID string `query:"entrega_id"`
	Q         string `query:"q" doc:"Número, chave ou placa"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

// MDFePagina é a página de manifestos.
type MDFePagina struct {
	Items   []MDFeDocumento `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

// ---------- configuração do motor ----------

// clienteMDFeDaLoja abre o cliente do MDF-e: o A1 do cofre, só em memória, e o mesmo sefaz.Cliente da NF-e, em homologação.
// Em modo simulado devolve o emissor simulado (nada vai à SEFAZ).
func (s *Service) clienteMDFeDaLoja(ctx context.Context, tx pgx.Tx, cfg FiscalConfig) (clienteMDFe, bool, error) {
	c := s.configEmissao()
	if c.Simulado {
		return mdfeSimulado{rejeitar: strings.Contains(cfg.RazaoSocial, "SIMULAR REJEICAO MDFE"), naoConsta: strings.Contains(cfg.RazaoSocial, "SIMULAR MDFE NAO CONSTA")}, true, nil
	}
	if s.cofre == nil {
		return nil, false, apperr.InvalidMsg("O servidor ainda não tem a chave de criptografia dos certificados (NITROUS_FISCAL_KEY). Avise o administrador.")
	}
	cert, err := s.CertificadoDaLoja(ctx, tx, cfg.LojaID)
	if err != nil {
		if _, ok := apperr.As(err); ok {
			return nil, false, err
		}
		return nil, false, apperr.InvalidMsg("O certificado digital da loja não pôde ser aberto: " + err.Error() + ".")
	}
	cli, err := sefaz.Novo(sefaz.Config{DiretorioSchemas: c.DiretorioSchemas, ExecutavelXMLLint: c.XMLLint, UF: cfg.UF, Ambiente: fiscal.Homologacao, Modelo: sefaz.ModeloMDFe, Certificado: cert, URLs: c.URLsMDFe, Raizes: c.RaizesMDFe})
	if err != nil {
		return nil, false, apperr.InvalidMsg("Não foi possível preparar o MDF-e: " + err.Error() + ".")
	}
	return cli, false, nil
}

// ---------- veículos (leitura; o cadastro é o de entrega_veiculos) ----------

func veiculosMDFe(ctx context.Context, tx pgx.Tx, soAtivos bool) ([]MDFeVeiculo, error) {
	q := `SELECT v.id, v.placa, v.descricao, v.uf, v.renavam, v.rntrc, v.tara_kg, v.capacidade_kg, v.capacidade_m3, v.tipo_rodado, v.tipo_carroceria, v.reboque, v.entregador_id,
			coalesce(f.nome, ''), coalesce(f.cpf, '') FROM entrega_veiculos v LEFT JOIN funcionarios f ON f.id = v.entregador_id WHERE v.deleted_at IS NULL`
	if soAtivos {
		q += ` AND v.ativo`
	}
	rows, err := tx.Query(ctx, q+` ORDER BY v.placa`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MDFeVeiculo{}
	for rows.Next() {
		var v MDFeVeiculo
		if err := rows.Scan(&v.ID, &v.Placa, &v.Descricao, &v.UF, &v.RENAVAM, &v.RNTRC, &v.TaraKG, &v.CapacidadeKG, &v.CapacidadeM3, &v.TipoRodado, &v.TipoCarroceria, &v.Reboque, &v.EntregadorID, &v.CondutorNome, &v.CondutorCPF); err != nil {
			return nil, err
		}
		v.CondutorCPF = br.Digits(v.CondutorCPF)
		v.FiscalOK = v.TaraKG > 0 && v.CapacidadeKG > 0
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------- preparo da emissão ----------

type paradaCargaMDFe struct {
	pedidoID uuid.UUID
	numero   int64
	status   string
	ordem    int
}

type cargaMDFe struct {
	id          uuid.UUID
	lojaID      uuid.UUID
	numero      int64
	status      string
	entregador  uuid.UUID
	veiculoID   *uuid.UUID
	percursoSug []string
	paradas     []paradaCargaMDFe
	notas       []MDFeNotaCarga
	pendencias  []string
	valor       decimal.Decimal
	pesoSug     decimal.Decimal
	ufFimSug    string
	ativo       *uuid.UUID
	lojaCfg     FiscalConfig
	condNome    string
	condCPF     string
	munUltimo   MDFeNotaCarga
	notasPorPed map[uuid.UUID][]int
}

func (s *Service) lerCargaMDFe(ctx context.Context, tx pgx.Tx, entregaID uuid.UUID, forUpdate bool) (*cargaMDFe, error) {
	c := &cargaMDFe{id: entregaID, notasPorPed: map[uuid.UUID][]int{}}
	q := `SELECT e.loja_id, e.numero, e.status, e.entregador_id, e.veiculo_id FROM entregas e WHERE e.id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	if err := tx.QueryRow(ctx, q, entregaID).Scan(&c.lojaID, &c.numero, &c.status, &c.entregador, &c.veiculoID); err != nil {
		if err == pgx.ErrNoRows {
			return nil, apperr.NotFound("Carga")
		}
		return nil, err
	}
	if _, err := perms.LojaAlvo(ctx, tx, c.lojaID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT p.pedido_id, coalesce(pd.numero_venda, pd.numero_orcamento, 0), p.status, p.ordem FROM entrega_paradas p JOIN pedidos pd ON pd.id = p.pedido_id
		WHERE p.entrega_id = $1 AND p.status <> 'nao_entregue' ORDER BY p.ordem`, entregaID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p paradaCargaMDFe
		if err := rows.Scan(&p.pedidoID, &p.numero, &p.status, &p.ordem); err != nil {
			rows.Close()
			return nil, err
		}
		c.paradas = append(c.paradas, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cfg, err := lerConfig(ctx, tx, c.lojaID, false)
	if err != nil {
		return nil, err
	}
	c.lojaCfg = cfg
	for _, m := range pendenciasConfig(cfg) {
		c.pendencias = append(c.pendencias, "Dados fiscais da loja: "+m)
	}
	if c.status != "pronta" && c.status != "em_rota" {
		c.pendencias = append(c.pendencias, "A carga precisa estar pronta ou em rota para emitir o MDF-e.")
	}
	if len(c.paradas) == 0 {
		c.pendencias = append(c.pendencias, "A carga não tem entregas.")
	}
	// Uma NF-e autorizada de saída por venda (a normal; devolução e complementar não viajam no manifesto).
	for _, p := range c.paradas {
		var n MDFeNotaCarga
		var cidade, uf, cod, nome string
		var total decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT n.id, n.numero, n.chave, n.total, coalesce(n.destinatario->>'nome',''), coalesce(n.destinatario->>'codigo_municipio',''),
				coalesce(n.destinatario->>'cidade',''), coalesce(n.destinatario->>'uf','')
			FROM notas_fiscais n WHERE n.pedido_id = $1 AND n.modelo = 55 AND n.status = 'autorizada' AND n.deleted_at IS NULL AND n.chave IS NOT NULL AND n.loja_id = $2
				AND n.tipo_operacao = 1 AND n.finalidade = 1 ORDER BY n.autorizada_em DESC NULLS LAST, n.numero DESC LIMIT 1`, p.pedidoID, c.lojaID).Scan(&n.NotaID, &n.Numero, &n.Chave, &total, &nome, &cod, &cidade, &uf)
		if err == pgx.ErrNoRows {
			c.pendencias = append(c.pendencias, fmt.Sprintf("A venda %d não tem NF-e autorizada desta loja (o CNPJ do emitente do manifesto é o da loja da carga).", p.numero))
			continue
		}
		if err != nil {
			return nil, err
		}
		var outro int64
		if err := tx.QueryRow(ctx, `SELECT d.numero FROM mdfe_itens i JOIN mdfe_documentos d ON d.id = i.mdfe_id WHERE i.chave = $1 AND d.status IN ('pendente','autorizado') AND d.entrega_id IS DISTINCT FROM $2 LIMIT 1`, n.Chave, entregaID).Scan(&outro); err == nil {
			c.pendencias = append(c.pendencias, fmt.Sprintf("A NF-e %d já está no MDF-e nº %d (ativo). Encerre ou cancele esse manifesto antes.", n.Numero, outro))
			continue
		} else if err != pgx.ErrNoRows {
			return nil, err
		}
		uf = strings.ToUpper(strings.TrimSpace(uf))
		cod = br.Digits(cod)
		if len(cod) != 7 {
			cod = codigoMunicipioPorLocal("", cidade, uf)
		}
		if len(cod) != 7 || uf == "" || uf == "EX" {
			c.pendencias = append(c.pendencias, fmt.Sprintf("A NF-e %d não tem município de entrega com código IBGE (ajuste o endereço do cliente).", n.Numero))
			continue
		}
		n.Destinatario, n.MunicipioCodigo, n.Municipio, n.UF, n.Valor = nome, cod, strings.ToUpper(strings.TrimSpace(cidade)), uf, total.StringFixed(2)
		if n.Municipio == "" {
			n.Municipio = cod
		}
		c.valor = c.valor.Add(total)
		c.notasPorPed[p.pedidoID] = append(c.notasPorPed[p.pedidoID], len(c.notas))
		c.notas = append(c.notas, n)
	}
	if len(c.notas) > 0 {
		c.munUltimo = c.notas[len(c.notas)-1]
		var ufs []string
		for _, n := range c.notas {
			ufs = append(ufs, n.UF)
		}
		c.percursoSug, c.ufFimSug = sefaz.SugerirPercurso(c.lojaCfg.UF, "", ufs)
		ids := make([]uuid.UUID, len(c.notas))
		for i, n := range c.notas {
			ids[i] = n.NotaID
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(ni.quantidade * coalesce(i.peso_bruto, 0)), 0) FROM nota_itens ni LEFT JOIN itens i ON i.id = ni.item_id WHERE ni.nota_id = ANY($1)`, ids).Scan(&c.pesoSug); err != nil {
			return nil, err
		}
	}
	var cpf string
	if err := tx.QueryRow(ctx, `SELECT nome, coalesce(cpf,'') FROM funcionarios WHERE id = $1`, c.entregador).Scan(&c.condNome, &cpf); err != nil && err != pgx.ErrNoRows {
		return nil, err
	}
	c.condCPF = br.Digits(cpf)
	var ativo uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM mdfe_documentos WHERE entrega_id = $1 AND status IN ('pendente','autorizado') ORDER BY created_at DESC LIMIT 1`, entregaID).Scan(&ativo); err == nil {
		c.ativo = &ativo
	} else if err != pgx.ErrNoRows {
		return nil, err
	}
	return c, nil
}

// PreparoMDFe mostra o que o MDF-e da carga levaria e o que impede de emitir.
func (s *Service) PreparoMDFe(ctx context.Context, entregaID uuid.UUID) (MDFePreparo, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.ver|fiscal.mdfe.emitir"); err != nil {
		return MDFePreparo{}, err
	}
	var out MDFePreparo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := s.lerCargaMDFe(ctx, tx, entregaID, false)
		if err != nil {
			return err
		}
		vs, err := veiculosMDFe(ctx, tx, true)
		if err != nil {
			return err
		}
		out = MDFePreparo{EntregaID: c.id, EntregaNumero: c.numero, Notas: c.notas, Pendencias: c.pendencias, UFInicio: c.lojaCfg.UF, UFFim: c.ufFimSug,
			ValorCarga: c.valor.StringFixed(2), PesoKG: c.pesoSug.StringFixed(3), CondutorNome: c.condNome, CondutorCPF: c.condCPF, Veiculos: vs, Ambiente: mdfeAmbiente, MDFeAtivo: c.ativo, Percurso: c.percursoSug, VeiculoID: c.veiculoID}
		if out.Percurso == nil {
			out.Percurso = []string{}
		}
		if out.Notas == nil {
			out.Notas = []MDFeNotaCarga{}
		}
		if out.Pendencias == nil {
			out.Pendencias = []string{}
		}
		return nil
	})
	return out, err
}

// ---------- emissão ----------

func codigoNumericoMDFe(numero int64) string {
	for {
		if cn := token.Codigo(8, "0123456789"); cn != fmt.Sprintf("%08d", numero) {
			return cn
		}
	}
}

func textoCStatMDFe(r sefaz.RetornoMDFe) string {
	return fmt.Sprintf("cStat %d: %s", r.CStat, limpa(r.XMotivo, 300))
}

// EmitirMDFe monta, assina, valida e transmite o manifesto da carga (recepção síncrona). Só homologação.
func (s *Service) EmitirMDFe(ctx context.Context, in MDFeEmitirInput) (MDFeDocumento, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.emitir"); err != nil {
		return MDFeDocumento{}, err
	}
	var id uuid.UUID
	var cli clienteMDFe
	var xml []byte
	var chave string
	var simulado bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := s.lerCargaMDFe(ctx, tx, in.EntregaID, true)
		if err != nil {
			return err
		}
		if c.ativo != nil {
			return apperr.Conflict("Esta carga já tem um MDF-e pendente ou autorizado. Encerre ou cancele o atual antes de emitir outro.")
		}
		if len(c.pendencias) > 0 {
			return apperr.InvalidMsg("Não dá para emitir o MDF-e ainda: " + strings.Join(c.pendencias, " "))
		}
		m, extra, err := s.montarMDFe(ctx, tx, c, in)
		if err != nil {
			return err
		}
		// A SEFAZ rejeita (cStat 609/611) um novo manifesto da mesma placa enquanto houver um aberto: avisa antes, com a saída.
		var abertoNum int64
		var abertoCarga *int64
		if e := tx.QueryRow(ctx, `SELECT d.numero, e.numero FROM mdfe_documentos d LEFT JOIN entregas e ON e.id = d.entrega_id WHERE d.placa = $1 AND d.status IN ('pendente','autorizado') ORDER BY d.created_at DESC LIMIT 1`,
			m.Tracao.Placa).Scan(&abertoNum, &abertoCarga); e == nil {
			carga := ""
			if abertoCarga != nil {
				carga = fmt.Sprintf(" (carga nº %d)", *abertoCarga)
			}
			return apperr.Conflict(fmt.Sprintf("A placa %s já tem o MDF-e nº %d%s autorizado e sem encerramento. Encerre-o em Fiscal › MDF-e (ação «Encerrar») antes de emitir outro.", m.Tracao.Placa, abertoNum, carga))
		} else if e != pgx.ErrNoRows {
			return e
		}
		numero, err := avancarUltimo(ctx, tx, c.lojaID, sefaz.ModeloMDFe, mdfeSerie, mdfeAmbiente)
		if err != nil {
			return err
		}
		if maior, e := maiorNumeroMDFe(ctx, tx, c.lojaID); e != nil {
			return e
		} else if maior >= numero {
			if err = elevarUltimo(ctx, tx, c.lojaID, sefaz.ModeloMDFe, mdfeSerie, mdfeAmbiente, maior); err != nil {
				return err
			}
			if numero, err = avancarUltimo(ctx, tx, c.lojaID, sefaz.ModeloMDFe, mdfeSerie, mdfeAmbiente); err != nil {
				return err
			}
		}
		m.Numero, m.Serie, m.CodigoNumerico, m.Emissao = int(numero), mdfeSerie, codigoNumericoMDFe(numero), time.Now().In(fusoUF(c.lojaCfg.UF)).Truncate(time.Second)
		x, k, err := sefaz.GerarXMLMDFe(m)
		if err != nil {
			return apperr.InvalidMsg("O MDF-e não passou na conferência: " + err.Error() + ".")
		}
		if cli, simulado, err = s.clienteMDFeDaLoja(ctx, tx, c.lojaCfg); err != nil {
			return err
		}
		if !simulado {
			if a, ok := cli.(*sefaz.Cliente); ok {
				if x, err = a.AssinarMDFe(x, k); err != nil {
					cli.Close()
					return apperr.InvalidMsg("Não foi possível assinar o MDF-e: " + limpa(err.Error(), 200) + ".")
				}
			}
		}
		xml, chave = x, k
		condutores, _ := json.Marshal(extra.condutores)
		if extra.reboques == nil {
			extra.reboques = []string{}
		}
		if m.Lacres == nil {
			m.Lacres = []string{}
		}
		autor := autorMDFe(ctx)
		err = tx.QueryRow(ctx, `INSERT INTO mdfe_documentos (loja_id, entrega_id, veiculo_id, funcionario_id, serie, numero, ambiente, status, chave, codigo_numerico, uf_inicio, uf_fim, placa, reboques, condutores, lacres,
				peso_kg, valor_carga, qtd_nfe, simulado, xml, emissao, criado_por)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'pendente',$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22) RETURNING id`,
			c.lojaID, c.id, extra.veiculoID, extra.funcionarioID, mdfeSerie, numero, mdfeAmbiente, chave, m.CodigoNumerico, m.UFInicio, m.UFFim, m.Tracao.Placa, extra.reboques, condutores, m.Lacres,
			m.PesoCarga.String(), m.ValorCarga.String(), len(c.notas), simulado, string(xml), m.Emissao, autor).Scan(&id)
		if err != nil {
			cli.Close()
			return err
		}
		for _, d := range m.Descargas {
			for _, k := range d.ChavesNFe {
				n := c.notaPorChave(k)
				if _, err = tx.Exec(ctx, `INSERT INTO mdfe_itens (mdfe_id, nota_id, chave, municipio_codigo, municipio_nome, uf, valor) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
					id, n.NotaID, k, n.MunicipioCodigo, n.Municipio, n.UF, n.Valor); err != nil {
					cli.Close()
					return err
				}
			}
		}
		return audit.Log(ctx, tx, "mdfe", id, "criado", map[string]any{"numero": numero, "chave": chave, "carga": c.numero})
	})
	if err != nil {
		return MDFeDocumento{}, err
	}
	defer cli.Close()

	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	r, envErr := cli.AutorizarMDFe(cctx, xml, chave)
	var out MDFeDocumento
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		switch {
		case envErr != nil:
			// Resposta perdida: o manifesto fica «pendente» (a SEFAZ pode tê-lo recebido); o usuário consulta pela chave.
			if _, e := tx.Exec(bg, `UPDATE mdfe_documentos SET motivo=$2, updated_at=now() WHERE id=$1`, id, limpa(envErr.Error(), 300)); e != nil {
				return e
			}
			if e := audit.Log(bg, tx, "mdfe", id, "envio_incerto", map[string]any{"erro": limpa(envErr.Error(), 300)}); e != nil {
				return e
			}
		case r.CStat == sefaz.CStatMDFeAutorizado:
			if _, e := tx.Exec(bg, `UPDATE mdfe_documentos SET status='autorizado', cstat=$2, motivo=$3, protocolo=$4, xml_proc=$5, autorizado_em=coalesce($6, now()), updated_at=now() WHERE id=$1`,
				id, r.CStat, limpa(r.XMotivo, 300), r.Protocolo, string(r.XMLProc), nuloSeZero(r.Autorizado)); e != nil {
				return e
			}
			if e := audit.Log(bg, tx, "mdfe", id, "autorizado", map[string]any{"protocolo": r.Protocolo, "simulado": simulado}); e != nil {
				return e
			}
		default:
			if _, e := tx.Exec(bg, `UPDATE mdfe_documentos SET status='rejeitado', cstat=$2, motivo=$3, updated_at=now() WHERE id=$1`, id, r.CStat, limpa(r.XMotivo, 300)); e != nil {
				return e
			}
			if e := audit.Log(bg, tx, "mdfe", id, "rejeitado", map[string]any{"cstat": r.CStat, "motivo": limpa(r.XMotivo, 300)}); e != nil {
				return e
			}
		}
		var e error
		out, e = s.lerMDFe(bg, tx, id)
		return e
	})
	if err != nil {
		return MDFeDocumento{}, err
	}
	if envErr != nil {
		return out, apperr.Conflict("Não foi possível confirmar o MDF-e com a SEFAZ: " + limpa(envErr.Error(), 300) + ". Consulte o MDF-e pela chave antes de emitir de novo.")
	}
	if out.Status == "rejeitado" {
		return out, apperr.InvalidMsg("A SEFAZ rejeitou o MDF-e. " + textoCStatMDFe(r))
	}
	return out, nil
}

func autorMDFe(ctx context.Context) *uuid.UUID {
	if p, err := perms.PrincipalUsuario(ctx); err == nil {
		u := p.UserID
		return &u
	}
	return nil
}

func nuloSeZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func maiorNumeroMDFe(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (int64, error) {
	var m int64
	err := tx.QueryRow(ctx, `SELECT coalesce(max(numero), 0) FROM mdfe_documentos WHERE loja_id=$1 AND serie=$2 AND ambiente=$3`, loja, mdfeSerie, mdfeAmbiente).Scan(&m)
	return m, err
}

func (c *cargaMDFe) notaPorChave(k string) MDFeNotaCarga {
	for _, n := range c.notas {
		if n.Chave == k {
			return n
		}
	}
	return MDFeNotaCarga{}
}

type extraMDFe struct {
	condutores    []MDFeCondutor
	reboques      []string
	funcionarioID *uuid.UUID
	veiculoID     *uuid.UUID
}

// montarMDFe monta o manifesto (sem número) a partir da carga e do pedido; confere veículo, condutor e peso.
func (s *Service) montarMDFe(ctx context.Context, tx pgx.Tx, c *cargaMDFe, in MDFeEmitirInput) (sefaz.MDFe, extraMDFe, error) {
	f := apperr.Fields{}
	var extra extraMDFe
	cfg := c.lojaCfg
	m := sefaz.MDFe{UF: cfg.UF, Ambiente: fiscal.Homologacao, VersaoAplic: "Nitrous-1.0", UFInicio: cfg.UF, CNPJ: br.DocCNPJ(cfg.CNPJ), IE: br.Digits(cfg.IE), Nome: cfg.RazaoSocial, Fantasia: cfg.Fantasia,
		Endereco:     sefaz.MDFeEndereco{Logradouro: cfg.Logradouro, Numero: cfg.Numero, Complemento: cfg.Complemento, Bairro: cfg.Bairro, CodMunicipio: cfg.CodigoMunicipio, Municipio: cfg.Cidade, CEP: br.Digits(cfg.CEP), UF: cfg.UF, Fone: br.Digits(cfg.Telefone), Email: cfg.Email},
		Carregamento: []sefaz.MDFeMunicipio{{Codigo: cfg.CodigoMunicipio, Nome: cfg.Cidade}}, UnidadeKG: true, InfComplementar: in.Complementares}
	if strings.EqualFold(strings.TrimSpace(cfg.IE), "ISENTO") {
		m.IE = ""
	}
	m.UFFim = strings.ToUpper(strings.TrimSpace(in.UFFim))
	if m.UFFim == "" {
		m.UFFim = c.ufFimSug
	}
	var ufsEntrega []string
	for _, n := range c.notas {
		ufsEntrega = append(ufsEntrega, n.UF)
	}
	if len(in.PercursoUFs) > 0 {
		for _, u := range in.PercursoUFs {
			m.Percurso = append(m.Percurso, strings.ToUpper(strings.TrimSpace(u)))
		}
	} else {
		m.Percurso, _ = sefaz.SugerirPercurso(m.UFInicio, m.UFFim, ufsEntrega)
	}
	// veículos
	vs, err := veiculosMDFe(ctx, tx, true)
	if err != nil {
		return m, extra, err
	}
	porID := map[uuid.UUID]MDFeVeiculo{}
	for _, v := range vs {
		porID[v.ID] = v
	}
	var veic MDFeVeiculo
	vid := in.VeiculoID
	if vid == nil {
		vid = c.veiculoID // o veículo em que a carga sai (ENT-02)
	}
	if vid == nil {
		f.Add("veiculo_id", "Escolha o veículo de tração (a carga não tem veículo).")
	} else if v, ok := porID[*vid]; !ok || v.Reboque {
		f.Add("veiculo_id", "Escolha o veículo de tração entre os veículos ativos do cadastro de veículos de entrega.")
	} else if !v.FiscalOK {
		f.Add("veiculo_id", "Complete os dados fiscais do veículo "+v.Placa+" (tara e capacidade em kg) em Vendas › Auxiliares › Veículos de entrega.")
	} else {
		veic = v
		extra.veiculoID = &v.ID
		m.RNTRC = v.RNTRC
		m.Tracao = sefaz.MDFeVeiculo{Placa: v.Placa, RENAVAM: v.RENAVAM, TaraKG: v.TaraKG, CapKG: v.CapacidadeKG, CapM3: v.CapacidadeM3, TipoRodado: v.TipoRodado, TipoCarroceria: v.TipoCarroceria, UF: v.UF}
	}
	vistos := map[uuid.UUID]bool{}
	for _, rid := range in.ReboqueIDs {
		if vistos[rid] {
			continue // o mesmo reboque repetido na lista entra uma vez só
		}
		vistos[rid] = true
		v, ok := porID[rid]
		if !ok || !v.Reboque {
			f.Add("reboque_ids", "Escolha reboques ativos do cadastro (veículos marcados como reboque).")
			break
		}
		m.Reboques = append(m.Reboques, sefaz.MDFeVeiculo{Placa: v.Placa, RENAVAM: v.RENAVAM, TaraKG: v.TaraKG, CapKG: v.CapacidadeKG, CapM3: v.CapacidadeM3, TipoCarroceria: v.TipoCarroceria, UF: v.UF})
		extra.reboques = append(extra.reboques, v.Placa)
	}
	// condutor: avulso, funcionário informado, entregador padrão do veículo ou o entregador da carga
	switch {
	case strings.TrimSpace(in.CondutorNome) != "" || in.CondutorCPF != "":
		cpf := br.Digits(in.CondutorCPF)
		if !br.ValidCPF(cpf) {
			f.Add("condutor_cpf", "CPF do condutor inválido.")
		}
		if len(strings.TrimSpace(in.CondutorNome)) < 2 {
			f.Add("condutor_nome", "Informe o nome do condutor.")
		}
		extra.condutores = []MDFeCondutor{{Nome: strings.TrimSpace(in.CondutorNome), CPF: cpf}}
	default:
		fid := c.entregador
		if veic.EntregadorID != nil {
			fid = *veic.EntregadorID
		}
		if in.FuncionarioID != nil {
			fid = *in.FuncionarioID
		}
		var nome, cpf string
		if err := tx.QueryRow(ctx, `SELECT nome, coalesce(cpf,'') FROM funcionarios WHERE id=$1 AND ativo`, fid).Scan(&nome, &cpf); err != nil {
			if err == pgx.ErrNoRows {
				f.Add("funcionario_id", "Funcionário não encontrado ou inativo.")
			} else {
				return m, extra, err
			}
		} else if cpf = br.Digits(cpf); !br.ValidCPF(cpf) {
			f.Add("funcionario_id", nome+" não tem CPF válido no cadastro. Informe o CPF no cadastro do funcionário ou use um condutor avulso.")
		} else {
			extra.condutores = []MDFeCondutor{{Nome: nome, CPF: cpf}}
			extra.funcionarioID = &fid
		}
	}
	for _, c := range extra.condutores {
		m.Condutores = append(m.Condutores, sefaz.MDFeCondutor{Nome: c.Nome, CPF: c.CPF})
	}
	// peso e valor
	peso, perr := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(in.PesoKG), ",", "."))
	if strings.TrimSpace(in.PesoKG) == "" {
		peso, perr = c.pesoSug, nil
	}
	if perr != nil || peso.Sign() <= 0 {
		f.Add("peso_kg", "Informe o peso total da carga em kg (nenhum item da carga tem peso cadastrado).")
	}
	m.PesoCarga, m.ValorCarga = peso.Round(4), c.valor
	for _, l := range in.Lacres {
		if l = strings.TrimSpace(l); l != "" {
			m.Lacres = append(m.Lacres, l)
		}
	}
	// descarregamento: uma entrada por município, na ordem das entregas
	idx := map[string]int{}
	for _, n := range c.notas {
		i, ok := idx[n.MunicipioCodigo]
		if !ok {
			i = len(m.Descargas)
			idx[n.MunicipioCodigo] = i
			m.Descargas = append(m.Descargas, sefaz.MDFeDescarga{Municipio: sefaz.MDFeMunicipio{Codigo: n.MunicipioCodigo, Nome: n.Municipio}})
		}
		m.Descargas[i].ChavesNFe = append(m.Descargas[i].ChavesNFe, n.Chave)
	}
	if err := f.Err(); err != nil {
		return m, extra, err
	}
	if err := sefaz.ValidarMDFe(m); err != nil {
		return m, extra, apperr.InvalidMsg("O MDF-e não passou na conferência: " + err.Error() + ".")
	}
	return m, extra, nil
}

// MDFeNaoEncerrado é um MDF-e que a SEFAZ ainda tem aberto para o CNPJ da loja.
type MDFeNaoEncerrado struct {
	Chave       string     `json:"chave"`
	LocalID     *uuid.UUID `json:"local_id,omitempty" doc:"MDF-e do Nitrous com esta chave, se houver"`
	LocalNumero *int64     `json:"local_numero,omitempty"`
	Placa       string     `json:"placa,omitempty"`
}

// MDFeNaoEncerrados é o resultado da consulta de não encerrados: só alerta, nada é alterado.
type MDFeNaoEncerrados struct {
	CStat    int                `json:"cstat"`
	Motivo   string             `json:"motivo"`
	Itens    []MDFeNaoEncerrado `json:"itens"`
	Aviso    string             `json:"aviso"`
	Simulado bool               `json:"simulado"`
}

// NaoEncerradosMDFe consulta na SEFAZ os manifestos do CNPJ da loja que seguem sem encerramento (MDFeConsNaoEnc). É só um alerta:
// quem encerra é o usuário, pela ação «Encerrar» do manifesto. Reconhece os que o Nitrous emitiu.
func (s *Service) NaoEncerradosMDFe(ctx context.Context, lojaStr string) (MDFeNaoEncerrados, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.ver"); err != nil {
		return MDFeNaoEncerrados{}, err
	}
	var cli clienteMDFe
	var cnpj string
	var sim bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, lojaStr)
		if err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx, loja, false)
		if err != nil {
			return err
		}
		cnpj = br.DocCNPJ(cfg.CNPJ)
		cli, sim, err = s.clienteMDFeDaLoja(ctx, tx, cfg)
		return err
	})
	if err != nil {
		return MDFeNaoEncerrados{}, err
	}
	defer cli.Close()
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	r, chaves, err := cli.NaoEncerradosMDFe(cctx, cnpj)
	if err != nil {
		return MDFeNaoEncerrados{}, apperr.Conflict("Não foi possível consultar a SEFAZ: " + limpa(err.Error(), 300) + ".")
	}
	out := MDFeNaoEncerrados{CStat: r.CStat, Motivo: limpa(r.XMotivo, 300), Itens: []MDFeNaoEncerrado{}, Simulado: sim}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, k := range chaves {
			it := MDFeNaoEncerrado{Chave: k}
			var id uuid.UUID
			var n int64
			var placa string
			if e := tx.QueryRow(ctx, `SELECT id, numero, placa FROM mdfe_documentos WHERE chave = $1`, k).Scan(&id, &n, &placa); e == nil {
				it.LocalID, it.LocalNumero, it.Placa = &id, &n, placa
			} else if e != pgx.ErrNoRows {
				return e
			}
			out.Itens = append(out.Itens, it)
		}
		return nil
	})
	switch {
	case len(out.Itens) > 0:
		out.Aviso = fmt.Sprintf("%d MDF-e seguem sem encerramento na SEFAZ. Encerre os que já terminaram a viagem: a SEFAZ rejeita novos manifestos da mesma placa enquanto houver um aberto, e os com mais de 30 dias travam o CNPJ.", len(out.Itens))
	case sim:
		out.Aviso = "Emissor simulado: a SEFAZ não foi consultada."
	default:
		out.Aviso = "Nenhum MDF-e sem encerramento na SEFAZ."
	}
	return out, err
}
