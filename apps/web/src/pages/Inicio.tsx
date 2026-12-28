import { Hammer } from "@phosphor-icons/react";
import { Link, useParams } from "@tanstack/react-router";
import { nomesEmBreve } from "../shell/modules";

export function EmBreve() {
  const { modulo } = useParams({ strict: false }) as { modulo: string };
  const info = nomesEmBreve[modulo] ?? { nome: "Módulo", etapa: "" };
  return (
    <div className="empty-state big reveal">
      <div className="empty-ic">
        <Hammer className="ic" style={{ width: 28, height: 28 }} />
      </div>
      <b>{info.nome} em desenvolvimento</b>
      <p>Este módulo está no planejamento {info.etapa ? `na ${info.etapa}` : "em breve"}. Por enquanto, os cadastros já estão prontos para uso.</p>
      <Link to="/cadastros/clientes" className="btn">
        Ir para Clientes
      </Link>
    </div>
  );
}
