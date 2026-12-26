import { useQueries } from "@tanstack/react-query";
import { CurrencyCircleDollar } from "@phosphor-icons/react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { naLojaDaTela } from "./Conta";
import { subCampo, type LinhaCampo } from "./carrinho-calculo";
import { apiNum, n2, parseNum } from "../../lib/numeros";

/**
 * Margem do pedido no rodapé: a sobra líquida da Conta da venda (§17.5), item a item, no preço que o cliente paga
 * (desconto da linha e o geral já dentro). Os números vêm do servidor (`POST /vendas/simulacao-item`, a mesma conta do
 * LX-02); aqui só se soma a sobra de cada linha vezes a quantidade. Sem `relatorios.custos.ver` nem renderiza.
 */
export function Margem({ linhas, totalFinal }: { linhas: LinhaCampo[]; totalFinal: number }) {
  const can = useCan();
  const subtotal = linhas.reduce((t, l) => t + subCampo(l), 0);
  const fator = subtotal > 0 ? totalFinal / subtotal : 1;
  const pode = can("relatorios.custos.ver");
  const sims = useQueries({
    queries: linhas.map((l) => {
      const q = parseNum(l.quantidade) || 0;
      const preco = apiNum(n2(q > 0 ? (subCampo(l) * fator) / q : 0));
      return {
        queryKey: ["campo", "simulacao", naLojaDaTela({ item_id: l.item_id, preco })],
        enabled: pode && q > 0 && Number(preco) > 0,
        staleTime: 30_000,
        queryFn: () => api.call(api.client.POST("/vendas/simulacao-item", { body: naLojaDaTela({ item_id: l.item_id, preco }) })),
      };
    }),
  });
  if (!pode || !linhas.length) return null;
  if (sims.some((s) => s.isPending && s.fetchStatus !== "idle")) return <div className="cp-mg" data-testid="campo-margem">Margem <b>calculando…</b></div>;
  const lidos = sims.map((s, i) => ({ s: s.data, q: parseNum(linhas[i].quantidade) || 0 })).filter((x) => x.s && !x.s.selos.includes("sem_custo"));
  if (!lidos.length) return <div className="cp-mg" data-testid="campo-margem">Margem <b>sem custo cadastrado</b></div>;
  const sobra = lidos.reduce((t, x) => t + (Number(x.s!.sobra) || 0) * x.q, 0);
  const receita = lidos.reduce((t, x) => t + (Number(x.s!.preco) || 0) * x.q, 0);
  const pct = receita > 0 ? (sobra / receita) * 100 : 0;
  return (
    <div className={`cp-mg ${sobra < 0 ? "neg" : ""}`} data-testid="campo-margem">
      <CurrencyCircleDollar className="ic" />
      {sobra < 0 ? "Prejuízo" : "Margem"} <b className="num">{brl(Math.abs(sobra))} · {n2(pct)}%</b>
      {lidos.length < linhas.length && <small> (parcial: há item sem custo)</small>}
    </div>
  );
}
