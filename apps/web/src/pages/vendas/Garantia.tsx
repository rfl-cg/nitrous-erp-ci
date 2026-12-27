import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, estadoDaLista } from "../../ui/ErroCarregar";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { ShieldCheck } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { Empty, ThAcoes } from "../../ui/ui";
import { dataBRd, VendasTabs } from "./comum";
import { digits } from "../../lib/format";
import { useDebouncedValor } from "../../lib/debounce";
import { qtd } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { CelulaProduto } from "../../ui/LinhaProduto";

const SITUACAO = { em_garantia: "Em garantia", vencida: "Vencida", sem_garantia: "Sem garantia" } as const;

/** GAR-01: consulta «Garantia»: por cliente (CPF/CNPJ, telefone ou nome) ou pelo número da venda. */
export function GarantiaConsulta() {
  const can = useCan();
  const nav = useNavigate();
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 300);
  const [numero, setNumero] = useState("");
  const filtrou = busca !== "" || Number(numero) > 0;
  const lista = useListaPaginada(["/garantias", busca, numero], (page, per_page) => api.call(api.client.GET("/garantias", { params: { query: { q: busca || undefined, numero: Number(numero) || undefined, page, per_page } } })), { enabled: filtrou });
  const itens = lista.data?.items ?? [];
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Garantia</h1>
          {filtrou && <ContagemLista lista={lista} />}
        </div>
      </div>
      <VendasTabs />
      <div className="toolbar garantia-filtros reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar cliente" data-testid="garantia-busca" placeholder="CPF/CNPJ, telefone ou nome do cliente"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/garantias", { params: { query: { q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (l) => ({ titulo: `${l.cliente_nome || "Consumidor"} · ${l.nome}`, detalhe: `Venda nº ${l.numero} · ${dataBRd(l.data_venda)}`, foto: l.foto_id ?? null }),
            abrir: (l) => nav({ to: "/vendas/$id", params: { id: l.pedido_id } }),
          }}
        />
        <input className="num garantia-numero" inputMode="numeric" value={numero} onChange={(e) => setNumero(digits(e.target.value))} placeholder="Nº da venda" aria-label="Número da venda" data-testid="garantia-numero" />
      </div>
      {filtrou && <AvisoAtualizar q={lista} />}
      {!filtrou ? (
        <Empty icon={<ShieldCheck className="ic" />} title="Consulte a garantia" text="Informe o cliente (CPF/CNPJ, telefone ou nome) ou o número da venda para ver o que ainda está na garantia." />
      ) : (
        <CorpoDaLista
          q={lista}
          oque="as garantias"
          vazio={itens.length === 0 ? <Empty icon={<ShieldCheck className="ic" />} title="Nenhum item encontrado" text="Confira o cliente ou o número da venda." /> : null}
        >
          <TabelaResponsiva rotulo="Garantia" paginada className="table-wrap reveal">
            <table>
              <thead>
                <tr>
                  <th>Venda</th>
                  <th>Data</th>
                  <th>Cliente</th>
                  <th>Item</th>
                  <th className="r">Qtd.</th>
                  <th>Garantia</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((l, k) => (
                  <tr key={`${l.pedido_id}-${l.item_id}-${k}`} data-testid="linha-garantia" data-situacao={l.situacao}>
                    <td className="mono">
                      <Link to="/vendas/$id" params={{ id: l.pedido_id }}>
                        {l.numero}
                      </Link>
                    </td>
                    <td>{dataBRd(l.data_venda)}</td>
                    <td>{l.cliente_nome || <span className="muted">Consumidor</span>}</td>
                    <td><CelulaProduto foto={l.foto_id}>{l.nome}</CelulaProduto></td>
                    <td className="r num">{qtd(l.quantidade)}</td>
                    <td>
                      {SITUACAO[l.situacao]}
                      {l.garantia_ate && <span className="pill-t">{l.situacao === "vencida" ? `vencida em ${dataBRd(l.garantia_ate)}` : `até ${dataBRd(l.garantia_ate)}`}</span>}
                    </td>
                    <td className="r">
                      {l.pode_devolver && can("vendas.devolucoes.criar") && (
                        <button className="btn" onClick={() => nav({ to: "/vendas/devolucoes/nova", search: { venda: l.numero } as never })} data-testid="abrir-devolucao">
                          Abrir devolução
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      )}
      {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
      {filtrou && estadoDaLista(lista, itens.length === 0) === "ok" && <CarregarMais lista={lista} avisarCorte={false} />}
    </>
  );
}
