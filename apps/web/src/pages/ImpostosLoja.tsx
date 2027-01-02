import { useLinhasComId } from "../lib/useLinhasComId";
import { msgErro } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./impostos-loja.css";
import { ApiError } from "@nitrous/api-client";
import { Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api, useCan } from "../lib/session";
import { Field, Input, Spinner, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { useLojas } from "../lib/listas-apoio";
import { decimalApi, numeroPlano, virgula } from "../lib/numeros";
import { SemSalvarNoCelular } from "./secoesNoCelular";

type Linha = { nome: string; percentual: string; base: "preco" | "agregado" };

const ponto = decimalApi;

/** Alíquotas de imposto de cada loja: base da estimativa da margem (LX-02) até o fiscal entrar em produção. */
export function ImpostosLoja() {
  const idsLinhas = useLinhasComId();
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const podeEditar = can("config.lojas");
  const lojas = useLojas();
  const [loja, setLoja] = useState("");
  useEffect(() => {
    if (!loja && lojas.data?.length) setLoja(lojas.data[0].id);
  }, [lojas.data, loja]);
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const [base, setBase] = useState<Linha[]>([]);
  const aliq = useQuery({ queryKey: ["aliquotas-loja", loja], refetchOnWindowFocus: JSON.stringify(linhas) === JSON.stringify(base), enabled: !!loja, queryFn: () => api.call(api.client.GET("/lojas/{id}/aliquotas", { params: { path: { id: loja } } })) });
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (!aliq.data) return;
    const carregadas = aliq.data.itens.map((i) => ({ nome: i.nome, percentual: virgula(i.percentual), base: (i.base ?? "preco") as Linha["base"] }));
    setBase(carregadas);
    setLinhas(carregadas);
  }, [aliq.data]);
  const total = linhas.reduce((s, l) => s + (Number(ponto(l.percentual)) || 0), 0);
  const muda = (i: number, mod: Partial<Linha>) => setLinhas((l) => l.map((x, j) => (j === i ? { ...x, ...mod } : x)));

  async function salvar() {
    setErro("");
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/lojas/{id}/aliquotas", { params: { path: { id: loja } }, body: { versao: aliq.data?.atualizado_em, itens: linhas.map((l) => ({ ...l, percentual: ponto(l.percentual) || "0" })) } }));
      await qc.invalidateQueries({ queryKey: ["aliquotas-loja", loja] });
      qc.invalidateQueries({ queryKey: ["conta-da-venda"] });
      toast("Alíquotas salvas.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  return (
    <div className="impostos-loja">
      <SemSalvarNoCelular sujo={podeEditar && JSON.stringify(linhas) !== JSON.stringify(base)} />
      <Head titulo="Impostos da loja">
        {podeEditar && (
          <button className="btn primary" onClick={salvar} disabled={salvando || aliq.isPending} data-testid="salvar-aliquotas">
            Salvar alíquotas
          </button>
        )}
      </Head>
      <p className="muted impostos-intro">
        Estimativa do imposto de cada venda, usada na margem de cada venda e na Conta da venda até o fiscal entrar em produção. Cada alíquota incide sobre o preço de venda; marque «apenas sobre o valor agregado» para descontar o crédito das compras (preço menos custo). Até 6 alíquotas, de 0 a 60%, somando menos de 90%.
      </p>
      <Field label="Loja">
        <select value={loja} onChange={(e) => setLoja(e.target.value)} aria-label="Loja" data-testid="aliquotas-loja">
          {(lojas.data ?? []).map((l) => (
            <option key={l.id} value={l.id}>
              {l.nome}
            </option>
          ))}
        </select>
        <ErroOpcoes q={lojas} oque="as lojas" />
      </Field>
      {erro && (
        <div className="aviso-erro" role="alert">
          {erro}
        </div>
      )}
      <AvisoAtualizar q={aliq} />
      {aliq.isPending && loja ? (
        <Spinner />
      ) : estadoDaLista(aliq, false) === "erro" ? (
        <ErroCarregar q={aliq} oque="as alíquotas da loja" />
      ) : (
        <div className="impostos-lista">
          {linhas.length === 0 && <p className="muted">Nenhuma alíquota: a margem desta loja é calculada sem imposto.</p>}
          {linhas.map((l, i) => (
            <div className="impostos-linha" key={idsLinhas.chave(i)} data-testid="aliquota-linha">
              <Field label="Nome">
                <Input value={l.nome} maxLength={40} disabled={!podeEditar} onChange={(e) => muda(i, { nome: e.target.value })} placeholder="ICMS, PIS/COFINS, DAS…" />
              </Field>
              <Field label="Percentual (%)">
                <Input value={l.percentual} inputMode="decimal" disabled={!podeEditar} onChange={(e) => muda(i, { percentual: e.target.value })} />
              </Field>
              <label className="impostos-agregado">
                <input type="checkbox" checked={l.base === "agregado"} disabled={!podeEditar} onChange={(e) => muda(i, { base: e.target.checked ? "agregado" : "preco" })} />
                Apenas sobre o valor agregado
              </label>
              {podeEditar && (
                <button className="icon-btn" aria-label={`Remover ${l.nome || "alíquota"}`} onClick={() => setLinhas(idsLinhas.remover(linhas, i))}>
                  <Trash className="ic" />
                </button>
              )}
            </div>
          ))}
          <div className="impostos-rodape">
            {podeEditar && linhas.length < 6 && (
              <button className="btn" onClick={() => setLinhas((l) => [...l, { nome: "", percentual: "", base: "preco" }])} data-testid="nova-aliquota">
                <Plus className="ic" /> Adicionar alíquota
              </button>
            )}
            <b className="num" data-testid="aliquotas-total">
              Total: {numeroPlano(total, 2)}%
            </b>
          </div>
        </div>
      )}
    </div>
  );
}
