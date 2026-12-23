import "./faixa-emergencia.css";
import { Siren } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { fmtHora } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";

// PERM-26: faixa vermelha permanente enquanto a pessoa está em acesso de emergência. Ao vencer, relê o «quem sou eu» para a faixa sair.
export default function FaixaEmergencia({ ate }: { ate: string }) {
  const qc = useQueryClient();
  const toast = useToast();
  useEffect(() => {
    const ms = new Date(ate).getTime() - Date.now() + 1500;
    const t = window.setTimeout(() => void qc.invalidateQueries(), Math.max(ms, 0));
    return () => window.clearTimeout(t);
  }, [ate, qc]);
  const { executar: encerrar, ocupado } = useAcaoUnica(async () => {
    try {
      await api.call(api.client.POST("/acesso/emergencia/encerrar"));
      await qc.invalidateQueries();
      toast("Acesso de emergência encerrado.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível encerrar a emergência."));
    }
  });
  return (
    <div className="faixa-emergencia" role="alert" data-testid="faixa-emergencia">
      <Siren size={20} weight="fill" aria-hidden="true" />
      <span>
        <b>Acesso de emergência</b> até {fmtHora(ate)}. Tudo o que você faz fica registrado e será revisado.
      </span>
      <button className="btn" type="button" disabled={ocupado} aria-busy={ocupado} onClick={() => void encerrar()}>Encerrar agora</button>
    </div>
  );
}
