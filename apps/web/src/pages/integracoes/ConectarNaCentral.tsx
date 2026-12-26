import { Link, useRouterState } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useCan } from "../../lib/session";

// INT-01: chamada padrão «Conectar» das telas que dependem de uma integração. Abre a Central no aplicativo certo e volta para cá.
export function useVoltarParaCa() {
  return useRouterState({ select: (s) => s.location.pathname + (s.location.searchStr ?? "") });
}

export function ConectarNaCentral({ app, nome, children, testid = "conectar-na-central" }: { app: string; nome: string; children?: ReactNode; testid?: string }) {
  const can = useCan();
  const voltar = useVoltarParaCa();
  return (
    <>
      {children}
      {can("integracoes.configurar") ? (
        <Link to={"/configuracoes/integracoes" as never} search={{ app, voltar } as never} className="btn sm conectar-central" data-testid={testid} aria-label={`Conectar ${nome}`}>
          Conectar
        </Link>
      ) : (
        <span className="muted" data-testid={`${testid}-sem-permissao`}>Peça a um administrador para conectar.</span>
      )}
    </>
  );
}
