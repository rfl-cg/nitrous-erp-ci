package notas

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// Os dourados da virada com a loja em «emitir»: cada item passa pelo aplicarRTC, como no montar, e o XML de 2026 leva o IBSCBS. Gerados
// por este arquivo sobre o código da main (9cede7c61), sem a linha que informa a data ao CalcularItem (o campo não existia). Não os
// regenere com o código novo.
func TestViradaAte2026EmEmitirIdenticoAoDeAntes(t *testing.T) {
	urls := dbtest.Exigir(t)
	ctx := context.Background()
	dbtest.Travar(t, urls.Admin)
	if err := db.Migrate(ctx, urls.Admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, urls.App)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := &Service{db: &db.DB{App: pool}}

	comIBSCBS := func(r *RegraTributacao) { r.IBSCBS.CBS.Aliquota, r.IBSCBS.IBSEstadual.Aliquota = "0.9", "0.1" }
	tributada := regraVirada("00", "01", func(r *RegraTributacao) {
		r.ICMS.Aliquota, r.ICMS.AliquotaFCP = "18", "2"
		r.IPI = RegraIPI{Situacao: "50", Aliquota: "5"}
		r.PIS.Aliquota, r.COFINS.Aliquota = "0.65", "3"
		comIBSCBS(r)
	})
	naoCumulativo := regraVirada("00", "01", func(r *RegraTributacao) {
		r.ICMS.Aliquota, r.PIS.Aliquota, r.COFINS.Aliquota = "20.5", "1.65", "7.6"
		comIBSCBS(r)
	})
	sn := regraVirada("102", "49", comIBSCBS)

	fim := time.Date(2026, 12, 31, 23, 59, 59, 0, brtVirada)
	for _, c := range []casoVirada{
		{nome: "emitir_normal_nfe", crt: 3, modelo: NFe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 1, regras: []RegraTributacao{tributada, naoCumulativo}},
		{nome: "emitir_normal_nfce", crt: 3, modelo: NFCe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 1, regras: []RegraTributacao{naoCumulativo}},
		{nome: "emitir_simples_nfe", crt: 1, modelo: NFe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 1, regras: []RegraTributacao{sn}},
		{nome: "emitir_simples_nfce", crt: 1, modelo: NFCe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 1, regras: []RegraTributacao{sn}},
	} {
		t.Run(c.nome, func(t *testing.T) {
			n, cfg := notaVirada(c, func(c casoVirada, e EntradaCalculo) ImpostosItem {
				e.Emissao = c.emissao
				imp := CalcularItem(e)
				loja := cfgSimplesTeste("")
				mun, _ := strconv.Atoi(loja.CodigoMunicipio)
				s.aplicarRTC(ctx, entradaRTC{Modo: modoEmitir, UF: c.uf, Municipio: mun, Modelo: c.modelo, CRT: c.crt, Presenca: 1, EnderecoDest: true,
					Data: c.emissao.In(brt), Regra: e.Regra, NCM: e.NCM, Quantidade: e.Quantidade, Produtos: e.Quantidade.Mul(e.ValorUnit), Frete: e.Frete,
					Desconto: e.Desconto, Numero: 1}, &imp)
				return imp
			})
			cfg.IBSCBSModo = modoEmitir
			got := retratoVirada(t, n, cfg)
			esperado, err := os.ReadFile(filepath.Join("testdata", "virada57", c.nome+".golden"))
			if err != nil {
				t.Fatalf("sem dourado OURO %s %s", c.nome, base64.StdEncoding.EncodeToString([]byte(got)))
			}
			if got != string(esperado) {
				t.Fatalf("a nota de 2026 em «emitir» mudou:\n--- antes\n%s\n--- agora\n%s", esperado, got)
			}
		})
	}
}
