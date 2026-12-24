// O rateio entre planos de contas e centros de custo, usado pelo lançamento e pela conta fixa (um só editor, uma só tabela).
import { Plus, Trash } from "@phosphor-icons/react";
import { useState } from "react";
import { brl } from "../../lib/format";
import { useCentros } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { ErroApoio } from "../../ui/ErroCarregar";
import { Field, Modal, Select, ThAcoes } from "../../ui/ui";
import { contasDoPlano, n4, OQUE, useFinPlano, useFinTabelasRateio, type Tipo } from "./comum";

export type LinhaRateio = { plano: string; centro: string; percentual: string };

/** As linhas do rateio já aplicado, só para leitura; o valor de cada uma é sobre o valor base. */
export function ResumoRateio({ linhas, valor, erro, rotulo }: { linhas: LinhaRateio[]; valor: number; erro?: string; rotulo: string }) {
  // erro-silencioso: quem mostra o resumo (lançamento e conta fixa) já tem o ErroApoio destas consultas
  const plano = useFinPlano();
  // erro-silencioso: o mesmo alerta das telas; repetir aqui mostraria dois iguais
  const centros = useCentros();
  return (
    <div className="table-wrap">
      <table aria-label={rotulo}>
        <thead>
          <tr>
            <th>Plano de contas</th>
            <th>Centro de custo</th>
            <th className="r">%</th>
            <th className="r">Valor</th>
          </tr>
        </thead>
        <tbody>
          {linhas.map((r, i) => (
            <tr key={i}>
              <td>{plano.data?.find((p) => p.id === r.plano)?.nome}</td>
              <td>{centros.data?.find((c) => c.id === r.centro)?.nome ?? <span className="muted">—</span>}</td>
              <td className="r num">{n4(parseNum(r.percentual))}</td>
              <td className="r num">{brl((valor * parseNum(r.percentual)) / 100)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {erro && <small className="err">{erro}</small>}
    </div>
  );
}

export function RateioModal({ tipo, valor, inicial, consulta, onClose, onSave, titulo = "Ratear o lançamento" }: { tipo: Tipo; valor: number; inicial: LinhaRateio[]; consulta: ReturnType<typeof useFinTabelasRateio>; onClose: () => void; onSave: (r: LinhaRateio[]) => void; titulo?: string }) {
  const plano = useFinPlano();
  const centros = useCentros();
  const tabelas = (consulta.data ?? []).filter((t) => t.ativo && (t.disponivel_em === "pagar_receber" || t.disponivel_em === tipo));
  const [linhas, setLinhas] = useState<LinhaRateio[]>(inicial);
  const idsLinhas = useLinhasComId();
  const soma = linhas.reduce((s, r) => s + parseNum(r.percentual), 0);
  const restante = 100 - soma;
  const set = (i: number, k: keyof LinhaRateio, v: string) => setLinhas(linhas.map((r, j) => (j === i ? { ...r, [k]: v } : r)));
  const ok = Math.abs(restante) < 0.0001 && linhas.length > 0 && linhas.every((r) => r.plano);
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={titulo}
      footer={
        <>
          <button className="btn ghost" onClick={() => onSave([])}>
            Remover rateio
          </button>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" disabled={!ok} onClick={() => onSave(linhas)} data-testid="aplicar-rateio">
            Aplicar rateio
          </button>
        </>
      }
    >
      {tabelas.length > 0 && (
        <Field label="Usar uma tabela de rateio">
          <Select
            value=""
            placeholder="Escolha uma tabela pronta"
            onChange={(e) => {
              const t = tabelas.find((x) => x.id === e.target.value);
              if (t) setLinhas(t.itens.map((i) => ({ plano: i.plano_conta_id, centro: i.centro_custo_id ?? "", percentual: n4(parseNum(i.percentual)) })));
            }}
            options={tabelas.map((t) => ({ value: t.id, label: t.nome }))}
          />
        </Field>
      )}
      <ErroApoio consultas={[[consulta, OQUE.rateio], [plano, OQUE.plano], [centros, OQUE.centros]]} />
      <div className="table-wrap fin-tabela-rateio" style={{ marginTop: 10 }}>
        <table aria-label="Linhas do rateio" className="linhas-cartoes">
          <thead>
            <tr>
              <th>Plano de contas</th>
              <th>Centro de custo</th>
              <th className="r" style={{ width: 110 }}>
                %
              </th>
              <th className="r" style={{ width: 110 }}>
                Valor
              </th>
              <ThAcoes style={{ width: 40 }} rotulo="Remover" />
            </tr>
          </thead>
          <tbody>
            {linhas.map((r, i) => (
              <tr key={idsLinhas.chave(i)}>
                <td className="nome" data-label="Plano de contas">
                  <select value={r.plano} onChange={(e) => set(i, "plano", e.target.value)} aria-label={`Plano de contas da linha ${i + 1}`}>
                    <option value="">Escolha</option>
                    {contasDoPlano(plano.data, tipo).map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.codigo} - {p.nome}
                      </option>
                    ))}
                  </select>
                </td>
                <td data-label="Centro de custo">
                  <select value={r.centro} onChange={(e) => set(i, "centro", e.target.value)} aria-label={`Centro de custo da linha ${i + 1}`}>
                    <option value="">Nenhum</option>
                    {(centros.data ?? []).map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.nome}
                      </option>
                    ))}
                  </select>
                </td>
                <td data-label="%">
                  <input inputMode="decimal" value={r.percentual} onChange={(e) => set(i, "percentual", e.target.value)} style={{ textAlign: "right" }} aria-label={`Porcentagem da linha ${i + 1}`} />
                </td>
                <td className="r num" data-label="Valor">{brl((valor * parseNum(r.percentual)) / 100)}</td>
                <td>
                  <button className="icon-btn" onClick={() => setLinhas(idsLinhas.remover(linhas, i))} aria-label={`Remover linha ${i + 1}`}>
                    <Trash className="ic" />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="addrow" style={{ justifyContent: "space-between" }}>
        <button className="btn" onClick={() => setLinhas([...linhas, { plano: "", centro: "", percentual: restante > 0 ? n4(restante) : "" }])}>
          <Plus className="ic" />
          Adicionar plano de contas
        </button>
        <span className="num">
          Total rateado <b>{n4(soma)}%</b> · Restante <b className={Math.abs(restante) > 0.0001 ? "fin-neg" : ""}>{n4(restante)}%</b>
        </span>
      </div>
    </Modal>
  );
}
