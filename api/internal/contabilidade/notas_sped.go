package contabilidade

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/db"
)

// DUP-195: a leitura de uma nota emitida (notas_fiscais) para o C100, a mesma nas duas EFD. Cada EFD escreve o SELECT dela com
// estas colunas no meio, nesta ordem, e o que só ela lê vem antes (`antes`) e depois (`depois`):
//
//	modelo::int, serie, numero, status, tipo_operacao::int, coalesce(chave, ''), emissao, data_saida, destinatario,
//	total, total_produtos, total_desconto, total_frete, total_seguro, total_outras,
//	total_bc_icms, total_icms, total_bc_st, total_st, total_ipi, total_pis, total_cofins
type linhaNotaSPED struct {
	modelo, serie, tipo int
	numero              int64
	status, chave       string
	dt, ds              time.Time
	dest                destJSON
	vDoc, vProd, vDesc  decimal.Decimal
	vFrt, vSeg, vOut    decimal.Decimal
	bc, icms, bcst, st  decimal.Decimal
	ipi, pis, cof       decimal.Decimal
}

// ler faz o rows.Scan da linha e decodifica o destinatário.
func (l *linhaNotaSPED) ler(rows pgx.Rows, antes []any, depois ...any) error {
	var dest []byte
	alvos := append(antes, &l.modelo, &l.serie, &l.numero, &l.status, &l.tipo, &l.chave, &l.dt, &l.ds, &dest,
		&l.vDoc, &l.vProd, &l.vDesc, &l.vFrt, &l.vSeg, &l.vOut, &l.bc, &l.icms, &l.bcst, &l.st, &l.ipi, &l.pis, &l.cof)
	if err := rows.Scan(append(alvos, depois...)...); err != nil {
		return err
	}
	return db.DecodificarJSON(dest, &l.dest, "notas_fiscais.destinatario")
}

// docNotaSPED são os campos do C100 que as duas EFD preenchem do mesmo jeito (sped.Documento e sped.ContribDoc têm os mesmos).
type docNotaSPED struct {
	oper, emit, mod, sit, ser, num, chave, indFrt string
	dtDoc, dtES                                   time.Time
	vlDoc, vlMerc, vlDesc, vlFrt, vlSeg, vlOut    decimal.Decimal
	bcICMS, icms, bcST, st, ipi, pis, cofins      decimal.Decimal
}

// docDaNota traduz a linha para o C100: operação (entrada/saída), emissão própria, situação e os valores.
func docDaNota(l linhaNotaSPED) docNotaSPED {
	d := docNotaSPED{oper: "1", emit: "0", mod: fmt.Sprint(l.modelo), chave: l.chave, indFrt: "9"}
	if l.tipo == 0 {
		d.oper = "0"
	}
	d.sit = map[string]string{"autorizada": "00", "cancelada": "02", "denegada": "04"}[l.status]
	d.ser, d.num, d.dtDoc, d.dtES = fmt.Sprint(l.serie), fmt.Sprint(l.numero), l.dt, l.ds
	d.vlDoc, d.vlMerc, d.vlDesc, d.vlFrt, d.vlSeg, d.vlOut = l.vDoc, l.vProd, l.vDesc, l.vFrt, l.vSeg, l.vOut
	d.bcICMS, d.icms, d.bcST, d.st, d.ipi, d.pis, d.cofins = l.bc, l.icms, l.bcst, l.st, l.ipi, l.pis, l.cof
	return d
}

// efd é o C100 da EFD ICMS/IPI.
func (d docNotaSPED) efd() sped.Documento {
	return sped.Documento{Oper: d.oper, Emit: d.emit, Mod: d.mod, Sit: d.sit, Ser: d.ser, Num: d.num, Chave: d.chave, DtDoc: d.dtDoc, DtES: d.dtES,
		VlDoc: d.vlDoc, VlDesc: d.vlDesc, VlMerc: d.vlMerc, VlFrt: d.vlFrt, VlSeg: d.vlSeg, VlOut: d.vlOut, IndFrt: d.indFrt,
		BCICMS: d.bcICMS, ICMS: d.icms, BCST: d.bcST, ST: d.st, IPI: d.ipi, PIS: d.pis, Cofins: d.cofins}
}

// contrib é o C100 da EFD Contribuições (o estabelecimento e o que a EFD acrescenta ficam com quem chama).
func (d docNotaSPED) contrib() sped.ContribDoc {
	return sped.ContribDoc{Oper: d.oper, Emit: d.emit, Mod: d.mod, Sit: d.sit, Ser: d.ser, Num: d.num, Chave: d.chave, DtDoc: d.dtDoc, DtES: d.dtES,
		VlDoc: d.vlDoc, VlDesc: d.vlDesc, VlMerc: d.vlMerc, VlFrt: d.vlFrt, VlSeg: d.vlSeg, VlOut: d.vlOut, IndFrt: d.indFrt,
		BCICMS: d.bcICMS, ICMS: d.icms, BCST: d.bcST, ST: d.st, IPI: d.ipi, PIS: d.pis, Cofins: d.cofins}
}
