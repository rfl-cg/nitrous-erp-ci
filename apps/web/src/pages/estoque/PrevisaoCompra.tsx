import { msgErroSimples } from "../../lib/erro";
import { Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api, useCan } from "../../lib/session";
import { Field, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { dataBRd } from "./comum";

// COM-04: previsão de entrega da compra de produtos e «confirmado pelo fornecedor». É só registro: nada é enviado ao fornecedor.
export function PrevisaoDaCompra({ compraId }: { compraId: string }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const prev = useQuery({ queryKey: ["compra-previsao", compraId], queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/previsao", { params: { path: { id: compraId } } })) });
  const [data, setData] = useState("");
  const [confirmado, setConfirmado] = useState(false);
  const [obs, setObs] = useState("");
  const [gravando, setGravando] = useState(false);
  const p = prev.data;
  useEffect(() => {
    if (!p) return;
    setData(p.prevista_em);
    setConfirmado(!!p.confirmado_em);
    setObs(p.observacao);
  }, [p]);
  if (!p && estadoDaLista(prev, false) === "erro")
    return (
      <div className="sec">
        <h3>Previsão de entrega</h3>
        <ErroCarregar q={prev} oque="a previsão de entrega" />
      </div>
    );
  if (!p) return null;
  const pode = can("estoque.compras.editar");
  const sujo = data !== p.prevista_em || confirmado !== !!p.confirmado_em || obs !== p.observacao;
  const gravar = async (body: { prevista_em: string; confirmado: boolean; observacao: string }) => {
    setGravando(true);
    try {
      await api.call(api.client.PUT("/compras-produtos/{id}/previsao", { params: { path: { id: compraId } }, body }));
      toast(body.prevista_em ? "Previsão de entrega salva" : "Previsão removida");
      for (const k of ["compra-previsao", "compras-produtos", "compras-atrasadas"]) qc.invalidateQueries({ queryKey: [k] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar a previsão."), "erro");
    } finally {
      setGravando(false);
    }
  };
  return (
    <div className="sec" data-testid="previsao-da-compra">
      <h3>Previsão de entrega</h3>
      {p.atrasada && (
        <p className="muted" style={{ margin: "0 0 8px", color: "var(--danger)" }} data-testid="compra-atrasada-aviso">
          <Warning className="ic" /> Atrasada há {p.dias_atraso} {p.dias_atraso === 1 ? "dia" : "dias"}: há mercadoria pendente de recebimento.
        </p>
      )}
      {pode ? (
        <>
          <Field label="Data prevista" hint={!p.prevista_em && p.sugerida_em ? `Sugestão: ${dataBRd(p.sugerida_em)} (${p.sugerida_origem === "cotacao" ? "prazo da cotação" : "prazo do fornecedor no produto"})` : undefined}>
            <input type="date" value={data} onChange={(e) => setData(e.target.value)} aria-label="Previsão de entrega" data-testid="previsao-data" />
          </Field>
          {!data && p.sugerida_em && (
            <button type="button" className="btn ghost" onClick={() => setData(p.sugerida_em)} data-testid="previsao-usar-sugestao">
              Usar a sugestão
            </button>
          )}
          <label className="check ck-toque" style={{ display: "flex", gap: 8, alignItems: "center", margin: "10px 0" }}>
            <input type="checkbox" checked={confirmado} disabled={!data} onChange={(e) => setConfirmado(e.target.checked)} data-testid="previsao-confirmado" />
            <span>Confirmado pelo fornecedor</span>
          </label>
          {p.confirmado_em && confirmado && (
            <small className="muted" style={{ display: "block", marginBottom: 8 }}>
              Confirmado em {dataBRd(p.confirmado_em)}{p.confirmado_por && ` · registrado por ${p.confirmado_por}`}
            </small>
          )}
          <Field label="Observação">
            <input value={obs} maxLength={500} onChange={(e) => setObs(e.target.value)} aria-label="Observação da previsão" disabled={!data} />
          </Field>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button type="button" className="btn primary" disabled={!sujo || gravando} onClick={() => gravar({ prevista_em: data, confirmado, observacao: obs })} data-testid="previsao-salvar">
              Salvar previsão
            </button>
            {p.prevista_em && (
              <button type="button" className="btn ghost" disabled={gravando} onClick={() => gravar({ prevista_em: "", confirmado: false, observacao: "" })} data-testid="previsao-remover">
                Remover
              </button>
            )}
          </div>
        </>
      ) : (
        <p className="muted" style={{ margin: 0 }}>
          {p.prevista_em ? `Prevista para ${dataBRd(p.prevista_em)}${p.confirmado_em ? " · confirmada pelo fornecedor" : ""}` : "Sem previsão de entrega."}
        </p>
      )}
    </div>
  );
}
