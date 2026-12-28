// IA-V2-08: joinha / polegar para baixo numa resposta do Assistente, com o motivo opcional. Só aparece com o recurso «joinha» ligado na empresa.
import { ThumbsDown, ThumbsUp } from "@phosphor-icons/react";
import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../lib/session";
import { Input } from "../../ui/ui";

type Voto = "positivo" | "negativo" | "nenhum";

export default function Joinha({ mensagemId, inicial }: { mensagemId: string; inicial?: "positivo" | "negativo" }) {
  const [voto, setVoto] = useState<Voto>(inicial ?? "nenhum");
  const [motivo, setMotivo] = useState("");
  const [enviado, setEnviado] = useState(false);
  const [erro, setErro] = useState("");
  const votar = useMutation({
    mutationFn: (corpo: { voto: Voto; motivo?: string }) => api.call(api.client.PUT("/ia/mensagens/{id}/voto", { params: { path: { id: mensagemId } }, body: corpo })),
    onError: (e) => setErro(e instanceof Error && e.message ? e.message : "Não foi possível registrar o seu voto."),
    onSuccess: () => setErro(""),
  });
  const escolher = (v: "positivo" | "negativo") => {
    const novo: Voto = voto === v ? "nenhum" : v; // tocar de novo no mesmo botão tira o voto
    setVoto(novo);
    setEnviado(false);
    if (novo !== "negativo") setMotivo("");
    votar.mutate({ voto: novo });
  };
  return (
    <div className="cv-joinha" data-testid="ia-joinha">
      <div className="cv-joinha-bt" role="group" aria-label="Esta resposta ajudou?">
        <button type="button" className="icon-btn" aria-pressed={voto === "positivo"} aria-label="A resposta ajudou" title="Ajudou" data-testid="ia-joinha-sim" disabled={votar.isPending} onClick={() => escolher("positivo")}><ThumbsUp className="ic" weight={voto === "positivo" ? "fill" : "regular"} /></button>
        <button type="button" className="icon-btn" aria-pressed={voto === "negativo"} aria-label="A resposta não ajudou" title="Não ajudou" data-testid="ia-joinha-nao" disabled={votar.isPending} onClick={() => escolher("negativo")}><ThumbsDown className="ic" weight={voto === "negativo" ? "fill" : "regular"} /></button>
      </div>
      {voto === "negativo" && !enviado && (
        <form className="cv-joinha-motivo" onSubmit={(e) => { e.preventDefault(); setEnviado(true); votar.mutate({ voto: "negativo", motivo: motivo.trim() }); }}>
          <Input value={motivo} maxLength={300} placeholder="O que faltou na resposta? (opcional)" aria-label="Motivo da avaliação negativa" data-testid="ia-joinha-motivo" onChange={(e) => setMotivo(e.target.value)} />
          <button type="submit" className="btn sm" disabled={votar.isPending} data-testid="ia-joinha-enviar">Enviar</button>
        </form>
      )}
      {voto !== "nenhum" && (enviado || voto === "positivo") && !votar.isPending && !erro && <span className="cv-joinha-ok" role="status" data-testid="ia-joinha-ok">Avaliação registrada.</span>}
      {erro && <span className="cv-joinha-erro" role="alert">{erro}</span>}
    </div>
  );
}
