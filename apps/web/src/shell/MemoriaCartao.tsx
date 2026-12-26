import { Brain, Trash } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { Button, Input, Spinner, useToast } from "../ui/ui";

/**
 * IA-V2-09 · «O que o Assistente lembra de você» (Minha conta): as preferências que só você vê, guarda e apaga.
 * Aparece quando a empresa liga a memória ou quando a pessoa ainda tem lembranças guardadas (para poder apagar).
 */
export function MemoriaCartao() {
  const toast = useToast();
  const qc = useQueryClient();
  const [texto, setTexto] = useState("");
  // erro-silencioso: o cartão é um extra de Minha conta; se a consulta falha ele simplesmente não aparece
  const q = useQuery({ queryKey: ["ia-memoria"], queryFn: () => api.call(api.client.GET("/ia/memoria")), retry: false });
  const atualizar = () => qc.invalidateQueries({ queryKey: ["ia-memoria"] });
  const guardar = useMutation({
    mutationFn: (t: string) => api.call(api.client.POST("/ia/memoria", { body: { texto: t } })),
    onSuccess: () => { setTexto(""); void atualizar(); toast("Preferência guardada"); },
    onError: (e) => toast(msgErro(e, "Não foi possível guardar agora.")),
  });
  const apagar = useMutation({
    mutationFn: (id: string) => api.call(api.client.DELETE("/ia/memoria/{id}", { params: { path: { id } } })),
    onSuccess: () => { void atualizar(); toast("Preferência apagada"); },
    onError: (e) => toast(msgErro(e, "Não foi possível apagar agora.")),
  });
  if (q.isLoading) return <div className="dfa-status" data-testid="memoria-cartao"><Spinner /></div>;
  const d = q.data;
  if (!d || (!d.ligado && d.itens.length === 0)) return null;
  return (
    <div className="dfa-status" data-testid="memoria-cartao" style={{ flexWrap: "wrap" }}>
      <span className="wi"><Brain className="ic lg" /></span>
      <div style={{ flex: 1, minWidth: 220 }}>
        <b>O que o Assistente lembra de você</b>
        <p>{d.ligado ? "Preferências que você pediu para o Assistente guardar. Só você vê, e você apaga quando quiser." : "A sua empresa desligou a memória do Assistente. O que você guardou antes continua aqui para apagar."}</p>
        {d.itens.length === 0 && <p data-testid="memoria-vazia">Nada guardado ainda.</p>}
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {d.itens.map((m) => (
            <li key={m.id} data-testid="memoria-item" style={{ display: "flex", alignItems: "center", gap: 8, minHeight: 44 }}>
              <span style={{ flex: 1 }}>{m.texto}</span>
              <button type="button" className="icon-btn" aria-label={`Apagar a preferência «${m.texto}»`} data-testid="memoria-apagar" disabled={apagar.isPending} onClick={() => apagar.mutate(m.id)}><Trash className="ic" /></button>
            </li>
          ))}
        </ul>
        {d.ligado && d.itens.length < d.limite && (
          <form className="memoria-nova" style={{ display: "flex", gap: 8, marginTop: 8 }} onSubmit={(e) => { e.preventDefault(); if (texto.trim()) guardar.mutate(texto.trim()); }}>
            <Input value={texto} maxLength={200} placeholder="Ex.: sempre mostrar os números por loja" aria-label="Nova preferência para o Assistente" data-testid="memoria-texto" onChange={(e) => setTexto(e.target.value)} />
            <Button type="submit" disabled={guardar.isPending || !texto.trim()} data-testid="memoria-guardar">Guardar</Button>
          </form>
        )}
      </div>
    </div>
  );
}
