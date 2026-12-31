import "./faixa-emergencia.css";
import { Eye } from "@phosphor-icons/react";
import { useEffect } from "react";
import { useAgora } from "../lib/agora";
import { api, comRenovacao, session } from "../lib/session";
import { lerSuporte, TELA_SUPORTE } from "../lib/suporte";
import { useAcaoUnica } from "../ui/useAcaoUnica";

// CD-17: faixa fixa enquanto a conta está aberta pelo suporte. Ao vencer o prazo ou ao sair, a aba vai para «o acesso terminou».
// Quem diz que venceu é o servidor: zerada a contagem, a faixa pergunta e o 401 encerra.
export default function FaixaSuporte({ empresa }: { empresa: string }) {
  const agora = useAgora(30_000);
  const fim = lerSuporte()?.fim ?? agora;
  const restam = Math.max(0, Math.ceil((fim - agora) / 60_000));
  const sair = async () => {
    await session.logout();
    window.location.replace(TELA_SUPORTE);
  };
  const { executar, ocupado } = useAcaoUnica(sair);
  useEffect(() => {
    // a cada batida pergunta ao servidor: acesso revogado ou vencido responde 401 e a aba sai da tela (comRenovacao, porque o
    // api-client não renova em /auth/*, e é na renovação que a aba de suporte se encerra)
    // melhor-esforço: sem rede a próxima batida pergunta de novo
    void comRenovacao(() => api.call(api.client.GET("/auth/me"))).catch(() => {});
  }, [agora]);
  return (
    <div className="faixa-emergencia" role="status" data-testid="faixa-suporte">
      <Eye size={20} weight="fill" aria-hidden="true" />
      <span>
        <b>Somente leitura</b> · suporte na conta de {empresa} · {restam === 1 ? "resta 1 minuto" : `restam ${restam} minutos`}
      </span>
      <button className="btn" type="button" disabled={ocupado} aria-busy={ocupado} onClick={() => void executar()}>Sair</button>
    </div>
  );
}
