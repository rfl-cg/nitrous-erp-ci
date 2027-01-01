// REG-05: Configurações › Usuários e acessos › Central de registros.
import { lazy, Suspense } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { Empty, Spinner } from "../../ui/ui";
import { useCan, useMe } from "../../lib/session";
import { PERM_LISTA, useRegistros } from "./dados";
import { Mesa } from "./Mesa";
import "./registros.css";

const Celular = lazy(() => import("./Celular"));

export function CentralDeRegistros() {
  const me = useMe();
  const can = useCan();
  if (me.isPending) return <Spinner />;
  if (!can(PERM_LISTA)) return <Empty title="Sem acesso à central de registros" text="Solicite ao administrador a permissão «Consultar a central de registros da empresa»." />;
  return <Vista />;
}

function Vista() {
  const r = useRegistros();
  const celular = useModoUI() === "celular";
  return celular ? (
    <Suspense fallback={<Spinner />}>
      <Celular r={r} />
    </Suspense>
  ) : (
    <Mesa r={r} />
  );
}
