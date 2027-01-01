import { CaretRight, Path as Route } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { escopoDe } from "../../lib/offline/armazem";
import { useCan, useMe } from "../../lib/session";
import { useRotaCampo } from "./rota-local";
import "./rota.css";

/** «Rota de hoje» no topo do catálogo (LX-05): quantas visitas já foram e a próxima. Só aparece com rota montada para hoje. */
function Cartao() {
  const { data: me } = useMe();
  const { hoje } = useRotaCampo(me ? escopoDe(me) : undefined);
  if (!hoje || !hoje.rota_id || hoje.paradas.length === 0) return null;
  const feitas = hoje.paradas.filter((p) => p.visita_id).length;
  const proxima = hoje.paradas.find((p) => !p.visita_id);
  return (
    <Link to="/campo/rota" className="cp-card rt-cartao" data-testid="campo-cartao-rota">
      <span className="rt-dia-ic"><Route className="ic" /></span>
      <span className="rt-cartao-tx">
        <b>Rota de hoje · {feitas} de {hoje.paradas.length}</b>
        <small>{proxima ? `Próxima: ${proxima.nome}` : "Todas as visitas concluídas"}</small>
      </span>
      <CaretRight className="ic" />
    </Link>
  );
}

export function CartaoRotaHoje() {
  const can = useCan();
  return can("rotas.visitar") ? <Cartao /> : null;
}
