import { LockSimple } from "@phosphor-icons/react";
import { Link, useRouterState } from "@tanstack/react-router";
import { itemAtivo } from "./menu-regras";
import { modulos } from "./modules";
import { useServicos } from "./servicos";
import { destinoDoItem } from "./servicos-regras";
import "./aviso-plano.css";

/** SAAS-03: na tela original de um serviço fora do plano, uma linha diz o que continua disponível. */
export function AvisoServico() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const search = useRouterState({ select: (s) => s.location.search as Record<string, unknown> });
  const { travaDe } = useServicos();
  const item = itemAtivo(modulos, path, search)?.item;
  const codigo = item && travaDe(item);
  if (!item || !codigo) return null;
  return (
    <div className="aviso-plano" role="status" data-testid="aviso-servico">
      <LockSimple className="ic" weight="bold" aria-hidden />
      <span>Este serviço não está incluído no plano da empresa. Os dados já registrados continuam disponíveis para consulta e exportação.</span>
      <Link to="/servicos/$codigo" params={{ codigo } as never} search={{ tela: destinoDoItem(item) } as never} className="aviso-plano-link">Ver serviço</Link>
    </div>
  );
}
