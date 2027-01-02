import { CelulaProduto } from "../../ui/LinhaProduto";
import { useQuery } from "@tanstack/react-query";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { Spinner } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { numeroPlano } from "../../lib/numeros";

const SELO: Record<string, { texto: string; classe: string }> = {
  prejuizo: { texto: "Prejuízo", classe: "s-cancel" },
  sem_custo: { texto: "Sem custo", classe: "s-wait" },
  custo_estimado: { texto: "Custo estimado", classe: "s-draft" },
};

export function SelosConta({ selos }: { selos: string[] }) {
  return (
    <>
      {selos.map((s) => (
        <span key={s} className={`status ${SELO[s]?.classe ?? "s-draft"}`}>
          {SELO[s]?.texto ?? s}
        </span>
      ))}
    </>
  );
}

const pct = (v: string) => `${numeroPlano(Number(v), 1)}%`;

/** "Conta da venda": para onde vai o dinheiro da venda (LX-02). Só para quem vê custos. */
export function ContaVenda({ id }: { id: string }) {
  const q = useQuery({ queryKey: ["conta-da-venda", id], queryFn: () => api.call(api.client.GET("/vendas/{id}/conta", { params: { path: { id } } })) });
  if (q.isLoading) return <Spinner />;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="a conta da venda" />;
  if (!q.data) return <div className="empty">Não foi possível montar a conta desta venda.</div>;
  const c = q.data;
  const negativa = Number(c.sobra) < 0;
  return (
    <div className="conta-venda" data-testid="conta-venda">
      <div className="conta-resumo">
        <div>
          <small className="muted">Margem</small>
          <div className={`valor num ${negativa ? "conta-neg" : ""}`} data-testid="conta-sobra">
            {brl(c.sobra)}
          </div>
          <small className="muted">{pct(c.margem)} da receita</small>
        </div>
        <div className="conta-selos">
          <SelosConta selos={c.selos} />
        </div>
      </div>
      {c.aviso && <p className="muted conta-aviso">{c.aviso}</p>}
      <ul className="conta-cascata" aria-label="Destino do valor">
        {c.etapas.map((e) => (
          <li key={e.id} className={`conta-etapa ${e.id === "sobra" ? "total" : ""}`} data-testid={`conta-${e.id}`}>
            <div className="conta-linha">
              <span>{e.rotulo}</span>
              <b className={`num ${e.id === "sobra" && negativa ? "conta-neg" : ""}`}>
                {e.id !== "receita" && e.id !== "sobra" ? "− " : ""}
                {brl(e.valor)}
              </b>
              <span className="muted num conta-pct">{pct(e.pct)}</span>
            </div>
            <div className="conta-barra" aria-hidden="true">
              <span style={{ width: `${Math.max(0, Math.min(100, Number(e.pct)))}%` }} className={e.id === "sobra" ? (negativa ? "neg" : "ok") : ""} />
            </div>
            {e.detalhe && <small className="muted">{e.detalhe}</small>}
          </li>
        ))}
      </ul>
      {(c.aliquotas.length > 0 || c.formas.some((f) => Number(f.valor) > 0) || Number(c.frete) > 0) && (
        <dl className="kv-l conta-extra">
          {c.aliquotas.map((a) => (
            <div className="conta-par" key={a.nome}>
              <dt>
                {a.nome} {pct(a.percentual)} {a.base === "agregado" ? "(sobre o valor agregado)" : ""}
              </dt>
              <dd className="num">{brl(a.valor)}</dd>
            </div>
          ))}
          {c.formas.filter((f) => Number(f.valor) > 0).map((f) => (
            <div className="conta-par" key={f.forma}>
              <dt>
                Taxas · {f.forma} ({f.parcelas} {f.parcelas === 1 ? "parcela" : "parcelas"})
              </dt>
              <dd className="num">{brl(f.valor)}</dd>
            </div>
          ))}
          {Number(c.frete) > 0 && (
            <div className="conta-par">
              <dt>Frete cobrado (repassado, fora da receita)</dt>
              <dd className="num">{brl(c.frete)}</dd>
            </div>
          )}
        </dl>
      )}
      <h3 style={{ fontSize: 14, margin: "18px 0 8px" }}>Por item</h3>
      <div className="table-wrap">
        <table aria-label="Por item" className="cartoes-cel lp-quebra" data-testid="conta-itens">
          <thead>
            <tr>
              <th>Item</th>
              <th className="r">Receita</th>
              <th className="r">Custo</th>
              <th className="r">Impostos</th>
              <th className="r">Comissão</th>
              <th className="r">Taxas</th>
              <th className="r">Margem</th>
              <th className="r">Preço mínimo unitário</th>
            </tr>
          </thead>
          <tbody>
            {c.itens.map((i) => (
              <tr key={i.ordem}>
                <td data-label="Item">
                  <CelulaProduto foto={i.foto_id}>{i.nome} <SelosConta selos={i.selos} /></CelulaProduto>
                </td>
                <td data-label="Receita" className="r num">{brl(i.receita)}</td>
                <td data-label="Custo" className="r num">{brl(i.custo)}</td>
                <td data-label="Impostos" className="r num">{brl(i.impostos)}</td>
                <td data-label="Comissão" className="r num">{brl(i.comissao)}</td>
                <td data-label="Taxas" className="r num">{brl(i.taxas)}</td>
                <td data-label="Margem" className={`r num ${Number(i.sobra) < 0 ? "conta-neg" : ""}`}>{brl(i.sobra)} <small className="muted">({pct(i.margem)})</small></td>
                <td data-label="Preço mínimo unitário" className="r num">{i.minimo_sem_prejuizo ? brl(i.minimo_sem_prejuizo) : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="muted conta-aviso">Os impostos são estimados pelas alíquotas da loja até o fiscal entrar em produção. O preço mínimo unitário é o menor valor sem prejuízo: considera custo, impostos e comissão, sem as taxas.</p>
    </div>
  );
}
