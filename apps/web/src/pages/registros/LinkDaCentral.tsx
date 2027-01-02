// REG-05: o caminho de volta, nos relatórios de logs do sistema, para quem pode abrir a central de registros.
import { Link } from "@tanstack/react-router";
import { useCan } from "../../lib/session";
import { PERM_LISTA } from "./dados";

export function LinkDaCentral({ grupo }: { grupo: string }) {
  const can = useCan();
  if (grupo !== "logs" || !can(PERM_LISTA)) return null;
  return (
    <Link className="btn" style={{ minHeight: 44, alignSelf: "flex-start" }} to="/configuracoes/registros">
      Abrir central de registros
    </Link>
  );
}
