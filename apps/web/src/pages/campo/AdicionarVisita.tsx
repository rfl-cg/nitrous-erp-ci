import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { fmtDiaSemanaMes } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { msgErroSimples } from "../../lib/erro";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { api } from "../../lib/session";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { FolhaCelular } from "./FolhaCelular";
import "./crm-campo.css";
import { ComMicrofone } from "../../ui/Microfone";

type Sugestao = Schemas["SugestaoVisita"];
const dataLonga = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "long");

/**
 * «Adicionar visita»: os sugeridos pela frequência primeiro, a busca na carteira e a posição no dia (melhor ordem ou no fim).
 * Serve ao vendedor (celular) e ao supervisor (computador, escolhendo o vendedor).
 */
export function AdicionarVisitaSheet({ data, vendedorId, onFechar, onAvulsa }: { data: string | null; vendedorId?: string; onFechar: () => void; onAvulsa?: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 250);
  const [posicao, setPosicao] = useState<"melhor" | "fim">("melhor");
  useReiniciarAoTrocar(data, () => { if (data) { setQ(""); setPosicao("melhor"); } });
  const lista = useQuery({
    queryKey: ["crm", "sugestoes", data, vendedorId ?? "", busca],
    enabled: !!data,
    queryFn: () => api.call(api.client.GET("/crm-campo/roteiro/sugestoes", { params: { query: { data: data!, vendedor_id: vendedorId, q: busca || undefined } } })),
  });
  const incluir = useMutation({
    mutationFn: (s: Sugestao) => api.call(api.client.POST("/crm-campo/roteiro/adicionar", { body: { data: data!, cliente_id: s.cliente_id, posicao, vendedor_id: vendedorId } })),
    onSuccess: (_d, s) => {
      toast(`${s.nome} incluído no roteiro`);
      void qc.invalidateQueries({ queryKey: ["crm"] });
      void qc.invalidateQueries({ queryKey: ["campo", "rota"] });
      onFechar();
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível incluir a visita."), "erro"),
  });
  const itens: Sugestao[] = lista.data ?? [];
  return (
    <FolhaCelular open={!!data} onClose={onFechar} title={data ? `Adicionar visita · ${dataLonga(data)}` : "Adicionar visita"} footer={<button type="button" className="btn" onClick={onFechar}>Cancelar</button>}>
      <div className="crm-add" data-testid="crm-adicionar">
        <ComMicrofone aoTexto={setQ}>
          <input className="in" type="search" inputMode="search" placeholder="Buscar cliente da carteira" aria-label="Buscar cliente da carteira" value={q} onChange={(e) => setQ(e.target.value)} data-testid="crm-add-busca" />
        </ComMicrofone>
        <div className="rt-campo">
          <span className="rt-lb">Posição no dia</span>
          <div className="seg crm-seg" role="group" aria-label="Posição no dia">
            <button type="button" aria-pressed={posicao === "melhor"} onClick={() => setPosicao("melhor")} data-testid="crm-pos-melhor">Melhor ordem</button>
            <button type="button" aria-pressed={posicao === "fim"} onClick={() => setPosicao("fim")} data-testid="crm-pos-fim">No fim</button>
          </div>
        </div>
        <div className="cp-lab"><span>{busca ? "Resultado da busca" : "Sugeridos pela frequência"}</span></div>
        {estadoDaLista(lista, itens.length === 0) === "carregando" ? <div className="cp-centro"><Spinner /></div> : estadoDaLista(lista, itens.length === 0) === "erro" ? <ErroCarregar q={lista} oque="as sugestões" /> : itens.length === 0 ? (
          <Empty title={busca ? "Nenhum cliente na carteira com esse nome" : "Nenhum cliente vence para este dia"} text={busca ? undefined : "Busque um cliente da carteira na busca acima."} />
        ) : (
          <ul className="crm-cands">
            {itens.map((s) => (
              <li className="crm-cand" key={s.cliente_id} data-testid="crm-sugestao">
                <span><b>{s.nome}</b><small>{[s.frequencia ? s.frequencia[0]!.toUpperCase() + s.frequencia.slice(1) : "", s.motivo, s.bairro].filter(Boolean).join(" · ")}</small></span>
                <button type="button" className="btn" disabled={incluir.isPending} onClick={() => incluir.mutate(s)} data-testid="crm-incluir">Incluir</button>
              </li>
            ))}
          </ul>
        )}
        {onAvulsa && (
          <>
            <div className="cp-lab"><span>Fora da frequência</span></div>
            <div className="crm-cand"><span><b>Visita avulsa</b><small>Cliente fora do roteiro (prospecção, cobrança, entrega)</small></span><button type="button" className="btn" onClick={onAvulsa} data-testid="crm-avulsa">Selecionar</button></div>
          </>
        )}
      </div>
    </FolhaCelular>
  );
}
