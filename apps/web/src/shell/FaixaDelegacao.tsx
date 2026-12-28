import "./faixa-delegacao.css";
import { UsersThree } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { dataBR } from "../lib/format";

// PERM-25 (§18 item 6): enquanto a pessoa atende pela delegação de outra, a faixa diz de quem e até quando.
export default function FaixaDelegacao({ delegacoes }: { delegacoes: Schemas["DelegacaoFaixa"][] }) {
  return (
    <div className="faixa-delegacao" role="status" data-testid="faixa-delegacao">
      <UsersThree size={20} weight="fill" aria-hidden="true" />
      <span>
        Você também está atuando por delegação: {delegacoes.map((d) => `${d.de_nome} até ${dataBR(d.fim)}`).join("; ")}. As ações realizadas por delegação são registradas.
      </span>
    </div>
  );
}
