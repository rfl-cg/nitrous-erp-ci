// IA-V2-09: o Assistente propõe guardar uma preferência da pessoa; nada é gravado até ela tocar em «Guardar».
import { Brain } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { api } from "../../lib/session";

export default function Lembrar({ textos }: { textos: string[] }) {
  const qc = useQueryClient();
  const [feitos, setFeitos] = useState<string[]>([]);
  const [erro, setErro] = useState("");
  const guardar = useMutation({
    mutationFn: (texto: string) => api.call(api.client.POST("/ia/memoria", { body: { texto } })),
    onSuccess: (_r, texto) => { setFeitos((f) => [...f, texto]); setErro(""); void qc.invalidateQueries({ queryKey: ["ia-memoria"] }); },
    onError: (e) => setErro(msgErro(e, "Não foi possível salvar agora.")),
  });
  return (
    <div className="cv-lembrar" data-testid="ia-lembrar">
      {textos.map((t) => (
        <div key={t} className="cv-lembrar-linha">
          <Brain className="ic" aria-hidden />
          <span>Salvar preferência: «{t}»</span>
          {feitos.includes(t)
            ? <span className="cv-lembrar-ok" role="status" data-testid="ia-lembrar-ok">Salvo em Minha conta</span>
            : <button type="button" className="btn sm" disabled={guardar.isPending} data-testid="ia-lembrar-guardar" onClick={() => guardar.mutate(t)}>Salvar</button>}
        </div>
      ))}
      {erro && <span className="cv-joinha-erro" role="alert">{erro}</span>}
    </div>
  );
}
