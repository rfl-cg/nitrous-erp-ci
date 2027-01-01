import "./plano.css";
import { useQuery } from "@tanstack/react-query";
import { FUSO_BRASILIA } from "../lib/datas";
import { dataBR } from "../lib/format";
import { AvisoLimite } from "../shell/AvisoLimite";
import { planoQuery } from "../shell/AvisoPlano";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Spinner } from "../ui/ui";
import { Head } from "./Configuracoes";

const limite = (n?: number | null) => (n == null ? "sem limite" : String(n));

/** EMP-04: o plano da empresa, o fim do teste e o uso dos limites. Quem ainda está no teste não tem limite; teste vencido = só consulta. */
export function Plano() {
  const q = useQuery(planoQuery);
  const { data, isPending } = q;
  return (
    <div className="plano-pagina">
      <Head titulo="Plano e período de teste" />
      {isPending && <Spinner />}
      {estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="o plano" />}
      {data && (
        <>
          {data.teste_vencido && (
            <section className="plano-card plano-vencido reveal" aria-label="Período de teste encerrado" data-testid="plano-vencido">
              <b>O período de teste terminou</b>
              <p>A empresa está em modo de consulta: é possível consultar e exportar tudo, mas não criar nem alterar. Os dados estão preservados; nada foi excluído.</p>
              <p>Para retomar as operações, contate o suporte do Nitrous e selecione um plano. Após a ativação, o acesso é restabelecido.</p>
            </section>
          )}
          <section className="plano-card reveal" aria-label="Plano atual">
            <div className="plano-linha"><span>Plano</span><b data-testid="plano-nome">{data.plano_nome}</b></div>
            <div className="plano-linha">
              <span>Situação</span>
              <b>{data.situacao === "teste" ? (data.teste_vencido ? "Período de teste encerrado" : "Em teste") : data.situacao === "ativa" ? "Ativa" : data.situacao === "suspensa" ? "Suspensa" : "Cancelada"}</b>
            </div>
            {data.situacao === "teste" && data.teste_ate && (
              <div className="plano-linha">
                <span>{data.teste_vencido ? "Encerrado em" : "Termina em"}</span>
                <b data-testid="plano-teste-ate">
                  {dataBR(data.teste_ate, { tz: FUSO_BRASILIA })}
                  {!data.teste_vencido && data.dias_restantes != null && <small> ({data.dias_restantes <= 0 ? "hoje" : data.dias_restantes === 1 ? "falta 1 dia" : `faltam ${data.dias_restantes} dias`})</small>}
                </b>
              </div>
            )}
          </section>
          <AvisoLimite recurso="usuarios" />
          <AvisoLimite recurso="lojas" />
          <section className="plano-card reveal" aria-label="Uso do plano">
            <div className="plano-linha"><span>Usuários ativos</span><b>{data.usuarios} de {limite(data.max_usuarios)}</b></div>
            <div className="plano-linha"><span>Lojas ativas</span><b>{data.lojas} de {limite(data.max_lojas)}</b></div>
            {data.situacao === "teste" && <p className="plano-nota">Durante o teste, todos os recursos estão disponíveis, sem os limites do plano. Os limites passam a ser aplicados na ativação.</p>}
            {data.situacao !== "teste" && (data.max_usuarios != null || data.max_lojas != null) && <p className="plano-nota">Limite excedido? Nada é excluído: apenas não é possível criar novos usuários ou lojas até a alteração do plano.</p>}
          </section>
          {!data.teste_vencido && (
            <section className="plano-card reveal" aria-label="Forma de contratação">
              <b>Deseja alterar o plano?</b>
              <p>Contate o suporte do Nitrous. O pagamento online ainda não está disponível: o plano é ativado pela equipe do Nitrous.</p>
            </section>
          )}
        </>
      )}
    </div>
  );
}
