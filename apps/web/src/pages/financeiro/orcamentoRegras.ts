// Regras e estado compartilhados do Orçamento de despesas entre computador e celular (CEL-14B, regra 8).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useRef } from "react";
import { NOMES_MES_CURTO, capitalizar } from "../../lib/datas";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { n2, paraCentavos, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { useFinPlano } from "./comum";

export const MESES_ORCAMENTO = NOMES_MES_CURTO.map(capitalizar);
export const ACOES_ORCAMENTO = [
  { value: "mostrar", label: "Apenas exibir" },
  { value: "avisar", label: "Avisar" },
  { value: "parar", label: "Parar" },
];
export const ROTULO_ACAO_ORCAMENTO: Record<string, string> = {
  mostrar: "Apenas exibir",
  avisar: "Avisar",
  parar: "Parar",
};

export type LinhaOrcamento = { acao: string; meses: string[] };
export type ItemOrcamento = Schemas["OrcamentoDespesa"];

export const reaisOrcamento = (cent: number) => (cent ? n2(cent / 100) : "");
export const centavosOrcamento = (s: string) => {
  const n = parseNum(s);
  return Number.isFinite(n) && n > 0 ? paraCentavos(n) : 0;
};
export const linhaOrcamentoVazia = (): LinhaOrcamento => ({ acao: "avisar", meses: Array(12).fill("") });
export const linhaOrcamentoDe = (it?: ItemOrcamento): LinhaOrcamento => (it ? { acao: it.acao, meses: it.meses_centavos.map(reaisOrcamento) } : linhaOrcamentoVazia());
export const linhaOrcamentoIgual = (a: LinhaOrcamento, b: LinhaOrcamento) =>
  a.acao === b.acao && a.meses.every((m, i) => centavosOrcamento(m) === centavosOrcamento(b.meses[i]));

export function useOrcamentoDespesas() {
  const me = useMe();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  // erro-silencioso: erro exibido via ErroCarregar em Orcamento.tsx e celular/OrcamentoCelular.tsx
  const plano = useFinPlano();
  const editar = can("financeiro.orcamento.editar");

  const [ano, setAno] = useEstadoDaTela("orcamento:ano", () => new Date().getFullYear());
  const [loja, setLoja] = useEstadoDaTela("orcamento:loja", "geral");
  const [busca, setBusca] = useEstadoDaTela("orcamento:busca", "");
  const [linhas, setLinhas] = useEstadoDaTela<Record<string, LinhaOrcamento>>("orcamento:linhas", {});

  // erro-silencioso: erro exibido via ErroCarregar em Orcamento.tsx e celular/OrcamentoCelular.tsx
  const dados = useQuery({
    queryKey: ["fin-orcamento", ano, loja],
    queryFn: () => api.call(api.client.GET("/financeiro/orcamento-despesas", { params: { query: { ano, loja_id: loja } } })),
  });

  const itens = useMemo(() => new Map((dados.data?.itens ?? []).map((i) => [i.categoria_id, i])), [dados.data]);
  const base = useMemo(() => {
    const m: Record<string, LinhaOrcamento> = {};
    for (const [id, it] of itens) m[id] = linhaOrcamentoDe(it);
    return m;
  }, [itens]);

  // ao trocar de ano, de loja ou quando chegam dados novos do servidor, limpa os rascunhos locais;
  // girar o aparelho ou uma gravação que falha não alteram `dados.data` (structural sharing), preservando o que foi digitado
  useReiniciarNaTela("orcamento:base", [ano, loja, dados.data], () => {
    setLinhas({});
  });

  const todasCategorias = useMemo(
    () => (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && (p.ativo || itens.has(p.id))),
    [plano.data, itens],
  );
  const categorias = useMemo(
    () => todasCategorias.filter((p) => !busca.trim() || `${p.codigo} ${p.nome}`.toLowerCase().includes(busca.trim().toLowerCase())),
    [todasCategorias, busca],
  );

  const atual = (id: string): LinhaOrcamento => linhas[id] ?? base[id] ?? linhaOrcamentoVazia();
  const sujas = todasCategorias.filter((c) => linhas[c.id] && !linhaOrcamentoIgual(linhas[c.id], base[c.id] ?? linhaOrcamentoVazia()));
  const mudar = (id: string, f: (l: LinhaOrcamento) => LinhaOrcamento) => setLinhas((s) => ({ ...s, [id]: f(s[id] ?? base[id] ?? linhaOrcamentoVazia()) }));
  const descartarCategoria = (id: string) =>
    setLinhas((s) => {
      const proximo = { ...s };
      delete proximo[id];
      return proximo;
    });

  const salvouRef = useRef(false);
  const { executar: executarSalvar, ocupado: salvando } = useAcaoUnicaDaTela("orcamento:salvar", async () => {
    salvouRef.current = false;
    if (sujas.length === 0) return;
    let feitos = 0;
    try {
      for (const c of sujas) {
        const l = linhas[c.id];
        await api.call(
          api.client.PUT("/financeiro/orcamento-despesas", {
            body: {
              ano,
              loja_id: loja === "geral" ? undefined : loja,
              categoria_id: c.id,
              acao: l.acao as "avisar",
              meses_centavos: l.meses.map(centavosOrcamento),
              versao: itens.get(c.id)?.atualizado_em,
            },
          }),
        );
        feitos++;
      }
      setLinhas({});
      salvouRef.current = true;
      toast(feitos === 1 ? "Orçamento salvo" : `${feitos} orçamentos salvos`);
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      await qc.invalidateQueries({ queryKey: ["fin-orcamento"] });
    }
  });
  const salvar = async () => {
    await executarSalvar();
    return salvouRef.current;
  };

  const totaisAno = useMemo(() => {
    let orcado = 0;
    let realizado = 0;
    for (const c of todasCategorias) {
      const l = linhas[c.id] ?? base[c.id] ?? linhaOrcamentoVazia();
      orcado += l.meses.reduce((s, m) => s + centavosOrcamento(m), 0);
      realizado += (itens.get(c.id)?.realizado_centavos ?? []).reduce((s, v) => s + v, 0);
    }
    return { orcado, realizado };
  }, [todasCategorias, linhas, base, itens]);

  const anos = [ano - 1, ano, ano + 1].filter((a, i, v) => v.indexOf(a) === i);
  const nomeLoja = loja === "geral" ? "Todas as lojas" : (me.data?.lojas.find((l) => l.id === loja)?.nome ?? "Loja");

  return {
    me,
    plano,
    editar,
    ano,
    setAno,
    loja,
    setLoja,
    nomeLoja,
    busca,
    setBusca,
    linhas,
    dados,
    falhou: dados.isError || plano.isError,
    itens,
    base,
    todasCategorias,
    categorias,
    atual,
    sujas,
    mudar,
    descartarCategoria,
    salvar,
    salvando,
    totaisAno,
    anos,
  };
}
