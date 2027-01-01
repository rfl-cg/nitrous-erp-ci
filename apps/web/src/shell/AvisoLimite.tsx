import { Warning } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { planoQuery } from "./AvisoPlano";
import { avisoDeLimite, type RecursoLimitado } from "./limite-regras";
import { useServicos } from "./servicos";
import "./aviso-plano.css";

/** SAAS-03: uso perto do limite do plano ou no limite. Só com o bloqueio de serviços ativado. */
export function AvisoLimite({ recurso }: { recurso: RecursoLimitado }) {
  const { dados } = useServicos();
  // erro-silencioso: aviso de uso; sem resposta do plano a tela segue igual e a API recusa o que passar do limite
  const { data } = useQuery({ ...planoQuery, retry: false, enabled: !!dados?.ativo });
  const aviso = dados?.ativo ? avisoDeLimite(data, recurso) : undefined;
  if (!aviso) return null;
  return (
    <div className={`aviso-plano ${aviso.atingido ? "vencido" : ""}`} role="status" data-testid={`aviso-limite-${recurso}`}>
      <Warning className="ic" weight="bold" aria-hidden />
      <span>{aviso.texto}</span>
    </div>
  );
}
