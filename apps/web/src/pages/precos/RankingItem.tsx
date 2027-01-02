import "./precos.css";
import { useQuery } from "@tanstack/react-query";
import { Empty, Spinner } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { FotoProduto } from "../../ui/FotoProduto";
import { api } from "../../lib/session";
import { brlCentavos, diaMes, difPct } from "./util";
import { numeroPlano } from "../../lib/numeros";

/** Nosso preço, top-3 dos concorrentes e os últimos preços de um item (LX-09). */
export function RankingItem({ itemId }: { itemId: string }) {
  const q = useQuery({
    queryKey: ["precos", "ranking", itemId],
    queryFn: () => api.call(api.client.GET("/precos-concorrentes/itens/{id}", { params: { path: { id: itemId } } })),
  });
  const data = q.data;
  if (q.isPending) return <div className="cp-centro"><Spinner /></div>;
  // TD-ERRO-LISTAS-e: o erro ganha o motivo e o «Tentar de novo»; com o ranking já guardado (Modo vendedor sem sinal) ele segue na tela
  if (!data) return <ErroCarregar q={q} oque="o produto" />;
  const nosso = data.nosso_preco_centavos;
  const dif = data.diferenca_bp;
  return (
    <div className="pc" data-testid="precos-ranking">
      <div className="pc-card">
        <div className="pc-nosso">
          <FotoProduto id={data.foto_id} />
          <span style={{ marginRight: "auto" }}><small>Nosso preço</small><b className="num">{brlCentavos(nosso)}</b></span>
          {dif !== undefined && dif !== null && (
            <span style={{ textAlign: "right" }}>
              <small>{dif > 0 ? "menor preço concorrente" : dif < 0 ? "somos os mais baratos" : "mesmo preço do menor"}</small>
              <span className={`pc-dif num ${dif > 0 ? "mais" : dif < 0 ? "menos" : ""}`} style={{ fontSize: 15 }}>{difPct(dif)}</span>
            </span>
          )}
        </div>
      </div>
      <div className="pc-lab"><span>Top-3 dos concorrentes</span></div>
      {data.top3.length === 0 ? (
        <Empty title="Sem preço de concorrente" text="Envie um encarte ou lance um preço manualmente para ver o ranking." />
      ) : (
        <ol className="pc-rank">
          {data.top3.map((p, i) => (
            <li key={p.empresa_id} className={p.vencido ? "vencido" : ""}>
              <span className="pos">{i + 1}</span>
              <b>{p.empresa}</b>
              <span className="v num">{brlCentavos(p.preco_centavos)}</span>
              <small>{p.origem === "manual" ? "Lançado manualmente" : "Encarte"} de {diaMes(p.observado_em)}{p.valido_ate ? (p.vencido ? " · vencido" : ` · válido até ${diaMes(p.valido_ate)}`) : ""}{p.qtd > 1 ? ` · combo de ${p.qtd}` : ""}</small>
            </li>
          ))}
          {nosso !== undefined && nosso !== null && (
            <li className="nos">
              <span className="pos">{Math.min(data.ultimos.filter((u) => u.preco_centavos <= nosso).length + 1, 99)}</span>
              <b>Nós</b>
              <span className="v num">{brlCentavos(nosso)}</span>
              <small>{data.custo_centavos != null ? `Custo ${brlCentavos(data.custo_centavos)}${data.margem_bp != null ? ` · margem ${numeroPlano(data.margem_bp / 100, 1)}%` : ""}` : "Preço de venda da tabela padrão"}</small>
            </li>
          )}
        </ol>
      )}
      {data.historico.length > 0 && (
        <>
          <div className="pc-lab"><span>Últimos preços</span></div>
          <div className="pc-card pc-hist">
            {data.historico.map((h, i) => (
              <div key={i}><span className="muted">{diaMes(h.observado_em)} · {h.empresa}</span><b className="num">{brlCentavos(h.preco_centavos)}</b></div>
            ))}
          </div>
        </>
      )}
    </div>
  );
}
