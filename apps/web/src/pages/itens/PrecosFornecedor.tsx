import { fmtData, fmtDiaISO as dia } from "../../lib/datas";
import { apiNum, numeroEntre, parseNum, qtd, quantidadeEditavel } from "../../lib/numeros";
// FOR-01: preço do fornecedor com vigência, desconto e histórico (aba «Fornecedores» da ficha do produto).
// A tabela vem de GET /produtos/{id}/precos-fornecedor; o melhor preço de hoje leva a marca «Melhor preço». Sem a permissão de custos
// o servidor devolve os preços vazios e a seção não aparece.
import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { PencilSimple } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../lib/session";
import { Field, Input, Modal, Spinner, useToast, ThAcoes } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import "./preco-fornecedor.css";
import { errosDeCampos } from "../../lib/erro";

type Linha = Schemas["PrecoFornecedor"];
type Hist = Schemas["HistoricoPreco"];

const SITUACAO: Record<string, string> = { vigente: "Vigente", futuro: "Vigência futura", vencido: "Vencido", sem_preco: "Sem preço" };
const ORIGEM: Record<string, string> = { manual: "Manual", xml: "XML de entrada", compra: "Compra" };

/** 2026-12-01 → 01/12/2026 (a data do banco é um dia, não um instante: sem fuso). */
/** 3.1500 → «3,15»; mantém até 4 casas só quando preciso. */
const moeda = (v?: string | null) => {
  if (!v) return "—";
  const n = parseNum(v);
  return Number.isFinite(n) ? numeroEntre(n, 2, 4) : "—";
};
const vigencia = (x: { valido_de?: string; valido_ate?: string }) => (x.valido_de || x.valido_ate ? `${x.valido_de ? dia(x.valido_de) : "sempre"} a ${x.valido_ate ? dia(x.valido_ate) : "sem fim"}` : "Sempre");

type Edit = { fornecedor_id: string; nome: string; preco: string; desconto_pct: string; valido_de: string; valido_ate: string; qtd_minima: string };

export function PrecosFornecedor({ itemId, podeEditar }: { itemId: string; podeEditar: boolean }) {
  const q = useQuery({ queryKey: ["precos-fornecedor", itemId], staleTime: 30_000, queryFn: () => api.call(api.client.GET("/produtos/{id}/precos-fornecedor", { params: { path: { id: itemId } } })) });
  const qc = useQueryClient();
  const toast = useToast();
  const [edit, setEdit] = useState<Edit | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  if (q.isLoading) return <Spinner />;
  // sem isto a falha escondia a seção, como se não houvesse preço de fornecedor (TD-ERRO-LISTAS-d)
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="os preços por fornecedor" />;
  const d = q.data;
  if (!d || !d.ver_precos || !d.fornecedores.length) return null;

  const abrir = (l: Linha) => {
    setErros({});
    setEdit({ fornecedor_id: l.fornecedor_id, nome: l.nome, preco: l.preco ? moeda(l.preco) : "", desconto_pct: l.desconto_pct ? moeda(l.desconto_pct) : "", valido_de: l.valido_de ?? "", valido_ate: l.valido_ate ?? "", qtd_minima: l.qtd_minima ? quantidadeEditavel(l.qtd_minima) : "" });
  };
  const salvar = async () => {
    if (!edit) return;
    setSalvando(true);
    setErros({});
    try {
      const r = await api.call(
        api.client.PUT("/produtos/{id}/precos-fornecedor/{fornecedor_id}", {
          params: { path: { id: itemId, fornecedor_id: edit.fornecedor_id } },
          body: { preco: apiNum(edit.preco), desconto_pct: apiNum(edit.desconto_pct), valido_de: edit.valido_de, valido_ate: edit.valido_ate, qtd_minima: apiNum(edit.qtd_minima) },
        }),
      );
      qc.setQueryData(["precos-fornecedor", itemId], r);
      toast("Preço do fornecedor salvo.");
      setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) setErros(errosDeCampos(e));
      else toast("Não foi possível salvar.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  const set = <K extends keyof Edit>(k: K, v: Edit[K]) => setEdit((x) => (x ? { ...x, [k]: v } : x));

  return (
    <section className="pf" data-testid="precos-fornecedor">
      <h3>Preço por fornecedor</h3>
      <p className="muted pf-nota">Valores por unidade de estoque. O melhor preço é o menor valor líquido de desconto entre os vigentes hoje que atendem à quantidade mínima; a sugestão de compra usa esse critério.</p>
      <div className="table-wrap">
        <table aria-label="Preço por fornecedor" className="cartoes-cel">
          <thead>
            <tr>
              <th>Fornecedor</th>
              <th className="r">Preço</th>
              <th className="r">Desconto</th>
              <th className="r">Líquido</th>
              <th className="r">Pedido mín.</th>
              <th>Vigência</th>
              <th>Situação</th>
              {podeEditar && <ThAcoes />}
            </tr>
          </thead>
          <tbody>
            {d.fornecedores.map((l) => (
              <tr key={l.fornecedor_id} data-testid="pf-linha" data-situacao={l.situacao} data-melhor={l.melhor ? "1" : "0"}>
                <td data-label="Fornecedor">
                  {l.nome} {l.melhor && <span className="pf-tag on">Melhor preço</span>}
                </td>
                <td className="r num" data-label="Preço">{moeda(l.preco)}</td>
                <td className="r num" data-label="Desconto">{l.desconto_pct ? `${moeda(l.desconto_pct)} %` : "—"}</td>
                <td className="r num" data-label="Líquido">{moeda(l.preco_liquido)}</td>
                <td className="r num" data-label="Pedido mín.">{l.qtd_minima ? qtd(l.qtd_minima) : "—"}</td>
                <td data-label="Vigência">{vigencia(l)}</td>
                <td data-label="Situação">
                  <span className={`pf-tag ${l.situacao}`}>{SITUACAO[l.situacao]}</span>
                </td>
                {podeEditar && (
                  <td className="pf-acoes">
                    <button type="button" className="btn ghost" onClick={() => abrir(l)} aria-label={`Editar preço de ${l.nome}`} data-testid="pf-editar">
                      <PencilSimple className="ic" />
                      Editar
                    </button>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {d.historico.length > 0 && (
        <details className="pf-hist" data-testid="pf-historico">
          <summary>Histórico de preços ({d.historico.length})</summary>
          <ul className="mini-list">
            {d.historico.map((h: Hist, i) => (
              <li key={i}>
                <span>
                  <b>{h.fornecedor_nome}</b> · {fmtData(h.em)}
                </span>
                <span className="num">
                  {h.preco_antigo ? moeda(h.preco_antigo) : "—"} → {h.preco_novo ? moeda(h.preco_novo) : "—"}
                  {h.desconto_novo ? ` (−${moeda(h.desconto_novo)} %)` : ""}
                </span>
                <span className="muted">{ORIGEM[h.origem]}{h.usuario ? ` · ${h.usuario}` : ""}</span>
              </li>
            ))}
          </ul>
        </details>
      )}

      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit ? `Preço em ${edit.nome}` : ""}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="pf-salvar">
              Salvar
            </button>
          </>
        }
      >
        {edit && (
          <div className="fgrid g2 pf-form">
            {erros._ && <small className="err">{erros._}</small>}
            <Field label="Preço (unidade de estoque)" error={erros["body.preco"] ?? erros.preco}>
              <Input inputMode="decimal" value={edit.preco} onChange={(e) => set("preco", e.target.value)} aria-label="Preço do fornecedor" />
            </Field>
            <Field label="Desconto (%)" error={erros["body.desconto_pct"] ?? erros.desconto_pct}>
              <Input inputMode="decimal" value={edit.desconto_pct} onChange={(e) => set("desconto_pct", e.target.value)} aria-label="Desconto em porcentagem" />
            </Field>
            <Field label="Vigente desde" error={erros["body.valido_de"] ?? erros.valido_de}>
              <Input type="date" value={edit.valido_de} onChange={(e) => set("valido_de", e.target.value)} aria-label="Vigente desde" />
            </Field>
            <Field label="Válido até" error={erros["body.valido_ate"] ?? erros.valido_ate}>
              <Input type="date" value={edit.valido_ate} onChange={(e) => set("valido_ate", e.target.value)} aria-label="Válido até" />
            </Field>
            <Field label="Pedido mínimo" error={erros["body.qtd_minima"] ?? erros.qtd_minima}>
              <Input inputMode="decimal" value={edit.qtd_minima} onChange={(e) => set("qtd_minima", e.target.value)} aria-label="Quantidade mínima de pedido" />
            </Field>
          </div>
        )}
      </Modal>
    </section>
  );
}
