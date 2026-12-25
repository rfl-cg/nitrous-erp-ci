package notasservico

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// O caminho principal do rtc-55, com a referência oficial do banco: a loja liberada no regime normal monta o grupo, e a DPS de
// produção gerada com ele passa no XSD de produção. A emissão inteira não roda em teste: o emissor simulado não emite em produção.
func TestIBSCBSDPSDeProducaoComOGrupo(t *testing.T) {
	urls := dbtest.Ambiente()
	dbtest.Travar(t, urls.Admin)
	if err := db.Migrate(t.Context(), urls.Admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), urls.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	banco := &db.DB{App: pool}
	s := NewService(banco, notas.NewService(banco, nil, nil, nil), true)

	dh := time.Date(2026, 12, 23, 12, 0, 0, 0, time.FixedZone("BRT", -10800))
	nota := NotaServico{Ambiente: int(fiscal.Producao), NBS: "115021000", CodigoTributacao: "010701"}
	cfg := ConfigNFSe{Regime: "normal", IBSCBSProducao: true}
	tomador := &fiscal.PessoaNFSe{Documento: "12345678909", Nome: "TOMADOR TESTE", Email: "tomador@nitrous.test",
		Endereco: &fiscal.Endereco{CodigoMunicipio: "3550308", CEP: "01001000", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro"}}

	// cIndOp 100301: sem o tomador com endereço, para antes do envio
	if _, err := s.ibscbsDPS(t.Context(), cfg, nota, dh, nil); err == nil || !strings.Contains(err.Error(), "E0187") {
		t.Fatalf("sem tomador: %v", err)
	}
	g, err := s.ibscbsDPS(t.Context(), cfg, nota, dh, tomador)
	if err != nil {
		t.Fatal(err)
	}
	if g == nil || !g.LiberadoProducao || g.IndicadorOperacao != "100301" || g.Classificacao != "000001" {
		t.Fatalf("grupo: %+v", g)
	}
	d := fiscal.DPS{Ambiente: fiscal.Producao, Serie: 1, Numero: 1, Emissao: dh, Competencia: dh, MunicipioEmissao: "3550308",
		Prestador: fiscal.PrestadorNFSe{PessoaNFSe: fiscal.PessoaNFSe{Documento: "12345678000195", InscricaoMunicipal: "123", Nome: "PRESTADOR TESTE"}, Regime: regimeNFSe(cfg)},
		Tomador:   tomador,
		Servico:   fiscal.ServicoNFSe{CodigoTributacaoNacional: nota.CodigoTributacao, NBS: nota.NBS, Descricao: "Serviço de teste", MunicipioPrestacao: "3550308"},
		Valores:   fiscal.ValoresNFSe{Servicos: "100.00", NaoInformarTributos: true}, ISSQN: fiscal.ISSQNNFSe{Tributacao: 1, Retencao: 1, Aliquota: "2.00"}, IBSCBS: g}
	b, _, err := nfse.GerarDPS(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := nfse.ValidarXSD(t.Context(), fiscal.Producao, "DPS_v1.01.xsd", b, ""); err != nil {
		t.Fatalf("XSD de produção: %v\n%s", err, b)
	}
	if !strings.Contains(string(b), "<gIBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib></gIBSCBS>") {
		t.Fatalf("grupo no XML: %s", b)
	}
}
