import { ehSemPermissao, msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { MODELO, type Modelo } from "./comum";

export function FinanceiroNota({ modelo, id }: { modelo: Modelo; id: string }) {
  const can = useCan();
  const toast = useToast();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [ocupado, setOcupado] = useState(false);
  const caminho = `${MODELO[modelo].api}/{id}/financeiro` as "/fiscal/nfe/{id}/financeiro";
  const estado = useQuery({ queryKey: ["nota-financeiro", modelo, id], queryFn: () => api.call(api.client.GET(caminho, { params: { path: { id } } })) });
  const f = estado.data;
  const gerar = async () => {
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST(caminho, { params: { path: { id } } }));
      toast(r.aviso || "Financeiro gerado");
      await qc.invalidateQueries({ queryKey: ["nota-financeiro", modelo, id] });
      await qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
    } catch (e) { toast(msgErroSimples(e, "Não foi possível gerar o financeiro."), "erro"); }
    finally { setOcupado(false); }
  };
  // a consulta falhou sem dado (403 segue escondido, como antes): o botão some calado; agora oferece tentar de novo (TD-ERRO-LISTAS-c)
  if (!f && estado.isError && !ehSemPermissao(estado.error))
    return <button className="btn ghost" data-testid="financeiro-nota-erro" title={msgErroLeitura(estado.error, "Não foi possível carregar o financeiro.")} onClick={() => void estado.refetch()}>Financeiro: tentar novamente</button>;
  if (!f) return null;
  return <>
    {f.pode_gerar && can(`financeiro.${f.tipo}.criar`) && <button className="btn ghost" disabled={ocupado} onClick={gerar}>Gerar financeiro</button>}
    {can(`financeiro.${f.tipo}.ver`) && <button className="btn ghost" disabled={ocupado} onClick={() => f.origem_id ? nav({ to: f.tipo === "pagar" ? "/financeiro/contas-a-pagar" : "/financeiro/contas-a-receber", search: { origem: f.origem, origem_id: f.origem_id } as never }) : toast(f.motivo || "Gere o financeiro desta nota primeiro.")}>Ver no financeiro</button>}
  </>;
}
