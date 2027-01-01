import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErro } from "../../lib/erro";
import { Check } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { brl, contagem } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Modal, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { apiNum, parseNum, qtd } from "../../lib/numeros";
import "../itens/preco-fornecedor.css";

// OE-12: sugestão de compra (reposição) como extensão da lista de compras de produtos: produtos abaixo do mínimo ou da previsão,
// agrupados por fornecedor, com o botão que gera uma compra em rascunho por fornecedor (sem prévia própria).

const SugestaoCompraCelular = lazy(() => import("./celular/SugestaoCompraCelular"));

export function useSugestaoCompra(open: boolean, onClose: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: erro exibido via estadoDaLista + ErroCarregar em SugestaoCompraModal e SugestaoCompraCelular
  const sug = useQuery({ queryKey: ["sugestao-reposicao"], enabled: open, queryFn: () => api.call(api.client.GET("/estoque/reposicao", { params: { query: {} } })) });
  const [fora, setFora] = useState<Record<string, boolean>>({});
  const [qtds, setQtds] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [geradas, setGeradas] = useState<{ numero: number; fornecedor_nome: string; total: string }[] | null>(null);

  const grupos = sug.data?.grupos ?? [];
  const escolhidos = grupos.flatMap((g) => (g.fornecedor_id ? g.itens.filter((i) => !fora[i.item_id]).map((i) => ({ g, i })) : []));
  const fechar = () => {
    setFora({});
    setQtds({});
    setErro("");
    setGeradas(null);
    onClose();
  };

  const gerar = async () => {
    setEnviando(true);
    setErro("");
    try {
      const r = await api.call(
        api.client.POST("/estoque/reposicao/compras", {
          body: { itens: escolhidos.map(({ g, i }) => ({ item_id: i.item_id, fornecedor_id: g.fornecedor_id, quantidade: apiNum(qtds[i.item_id] ?? i.sugerida) })) },
        }),
      );
      qc.invalidateQueries({ queryKey: ["sugestao-reposicao"] });
      qc.invalidateQueries({ queryKey: ["compras-produtos"] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
      setGeradas(r.compras);
    } catch (e) {
      const msg = msgErro(e, "Não foi possível gerar as compras");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  return { sug, fora, setFora, qtds, setQtds, erro, enviando, geradas, grupos, escolhidos, fechar, gerar };
}

export type EstadoSugestaoCompra = ReturnType<typeof useSugestaoCompra>;

export function SugestaoCompraModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const can = useCan();
  const celular = useModoUI() === "celular";
  const s = useSugestaoCompra(open, onClose);

  if (celular) {
    return (
      <Suspense fallback={null}>
        <SugestaoCompraCelular open={open} s={s} />
      </Suspense>
    );
  }

  const rodape = s.geradas ? (
    <button className="btn primary" onClick={s.fechar} data-testid="sugestao-fechar">
      Fechar
    </button>
  ) : (
    <>
      <button className="btn ghost" onClick={s.fechar}>
        Cancelar
      </button>
      {can("estoque.compras.criar") && (
        <button className="btn primary" onClick={() => void s.gerar()} disabled={s.enviando || s.escolhidos.length === 0} data-testid="gerar-compras-reposicao">
          <Check className="ic" />
          Gerar compras ({new Set(s.escolhidos.map((x) => x.g.fornecedor_id)).size})
        </button>
      )}
    </>
  );

  return (
    <Modal open={open} onClose={s.fechar} title="Sugestão de compra" footer={rodape} wide>
      {s.geradas ? (
        <div data-testid="sugestao-gerada">
          <h3 style={{ marginTop: 0 }}>
            <Check className="ic" /> {contagem(s.geradas.length, "compra gerada", "compras geradas")} em rascunho
          </h3>
          <ul className="mini-list">
            {s.geradas.map((c) => (
              <li key={c.numero}>
                <span>
                  nº {c.numero} · {c.fornecedor_nome}
                </span>
                <b className="num">{brl(c.total)}</b>
              </li>
            ))}
          </ul>
          <small className="muted">Elas não lançam estoque nem financeiro: confira na lista, receba a mercadoria e confirme.</small>
        </div>
      ) : estadoDaLista(s.sug, false) === "erro" ? (
        <ErroCarregar q={s.sug} oque="a sugestão de compra" />
      ) : s.sug.isLoading || !s.sug.data ? (
        <p className="muted" role="status">Carregando…</p>
      ) : s.grupos.length === 0 ? (
        <p data-testid="sugestao-vazia">Nenhuma reposição necessária: o estoque está acima do mínimo e da previsão (considerando o que está a receber).</p>
      ) : (
        <div data-testid="sugestao-lista">
          <p className="muted" style={{ marginTop: 0 }}>
            {s.sug.data.loja_nome}. Média de saída dos últimos {s.sug.data.dias_media} dias, vezes o prazo do fornecedor + {s.sug.data.dias_seguranca} de margem; já descontado o que está a receber. Quantidades em unidades de estoque.
          </p>
          {s.grupos.map((g) => (
            <div key={g.fornecedor_id ?? "sem"} className="sec" data-testid="sugestao-grupo">
              <h3>
                {g.fornecedor_nome || "Sem fornecedor"} · <span className="num">{brl(g.total)}</span>
              </h3>
              {!g.fornecedor_id && <small className="muted">Cadastre o fornecedor no produto (ou compre uma vez) para gerar a compra.</small>}
              <ul className="mini-list" style={{ listStyle: "none", padding: 0, display: "grid", gap: 10 }}>
                {g.itens.map((i) => (
                  <li key={i.item_id} style={{ display: "grid", gap: 6 }}>
                    <CelulaProduto foto={i.foto_id}>
                      <div className="cell-name">
                        <b>{i.nome}</b>
                        <small>
                          {i.codigo} · saldo {qtd(i.atual)} {i.unidade} · mínimo {qtd(i.minimo)} · a receber {qtd(i.a_chegar)} · {i.motivo === "abaixo_do_minimo" ? "abaixo do mínimo" : "pela previsão de saída"}
                        </small>
                        {i.fornecedor_motivo && (
                          <small className="repos-motivo-forn" data-testid="repos-motivo-fornecedor">
                            {i.fornecedor_motivo}
                          </small>
                        )}
                      </div>
                    </CelulaProduto>
                    {g.fornecedor_id && (
                      <span style={{ display: "inline-flex", gap: 8, alignItems: "center" }}>
                        <input type="checkbox" checked={!s.fora[i.item_id]} onChange={(e) => s.setFora({ ...s.fora, [i.item_id]: !e.target.checked })} aria-label={`Incluir ${i.nome}`} style={{ width: 22, height: 22 }} />
                        <input className="cell num" style={{ width: 110, textAlign: "right" }} inputMode="decimal" value={s.qtds[i.item_id] ?? i.sugerida} onChange={(e) => s.setQtds({ ...s.qtds, [i.item_id]: e.target.value })} aria-label={`Quantidade a comprar de ${i.nome}`} />
                        {i.custo_unit !== "" && <small className="muted">{brl(String(parseNum(s.qtds[i.item_id] ?? i.sugerida) * parseNum(i.custo_unit)))}</small>}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          ))}
          {s.erro && (
            <p className="erro-txt" role="alert">
              {s.erro}
            </p>
          )}
        </div>
      )}
    </Modal>
  );
}
