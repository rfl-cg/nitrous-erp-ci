import "./plano.css";
import { useQuery } from "@tanstack/react-query";
import { FUSO_BRASILIA } from "../lib/datas";
import { dataBR } from "../lib/format";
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
            <section className="plano-card plano-vencido reveal" aria-label="Teste terminado" data-testid="plano-vencido">
              <b>O período de teste terminou</b>
              <p>A empresa ficou só para consulta: você vê e exporta tudo, mas não cria nem altera nada. Seus dados estão guardados, nada foi apagado.</p>
              <p>Para voltar a trabalhar, fale com o suporte do Nitrous e escolha um plano. Assim que o plano for ativado, tudo volta ao normal.</p>
            </section>
          )}
          <section className="plano-card reveal" aria-label="Plano atual">
            <div className="plano-linha"><span>Plano</span><b data-testid="plano-nome">{data.plano_nome}</b></div>
            <div className="plano-linha">
              <span>Situação</span>
              <b>{data.situacao === "teste" ? (data.teste_vencido ? "Teste terminado" : "Em teste") : data.situacao === "ativa" ? "Ativa" : data.situacao === "suspensa" ? "Suspensa" : "Cancelada"}</b>
            </div>
            {data.situacao === "teste" && data.teste_ate && (
              <div className="plano-linha">
                <span>{data.teste_vencido ? "Terminou em" : "Termina em"}</span>
                <b data-testid="plano-teste-ate">
                  {dataBR(data.teste_ate, { tz: FUSO_BRASILIA })}
                  {!data.teste_vencido && data.dias_restantes != null && <small> ({data.dias_restantes <= 0 ? "hoje" : data.dias_restantes === 1 ? "falta 1 dia" : `faltam ${data.dias_restantes} dias`})</small>}
                </b>
              </div>
            )}
          </section>
          <section className="plano-card reveal" aria-label="Uso do plano">
            <div className="plano-linha"><span>Usuários ativos</span><b>{data.usuarios} de {limite(data.max_usuarios)}</b></div>
            <div className="plano-linha"><span>Lojas ativas</span><b>{data.lojas} de {limite(data.max_lojas)}</b></div>
            {data.situacao === "teste" && <p className="plano-nota">Durante o teste você usa tudo, sem os limites do plano. Eles passam a valer quando o plano for ativado.</p>}
            {data.situacao !== "teste" && (data.max_usuarios != null || data.max_lojas != null) && <p className="plano-nota">Passou do limite? Nada é apagado: só não dá para criar mais usuários ou lojas até mudar de plano.</p>}
          </section>
          {!data.teste_vencido && (
            <section className="plano-card reveal" aria-label="Como contratar">
              <b>Quer mudar de plano?</b>
              <p>Fale com o suporte do Nitrous. O pagamento online ainda não existe: o plano é ativado por nós, e você continua de onde parou.</p>
            </section>
          )}
        </>
      )}
    </div>
  );
}
