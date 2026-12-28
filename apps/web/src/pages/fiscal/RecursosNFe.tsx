import { useQueryClient } from "@tanstack/react-query";
import type { Schemas } from "@nitrous/api-client";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Spinner, Switch, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useRecursosNFe } from "./recursos";

const RECURSOS: [keyof Schemas["RecursosNFe"], string, string][] = [
  ["transporte_retencoes", "Veículo, reboques e retenções na NF-e", "Placa e RNTC do veículo, retenção do ICMS do transporte e retenções de tributos federais."],
  ["regras_ncm", "Aplicar as regras fiscais por NCM", "Aplica-se ao produto sem regra própria nem do respectivo grupo. As regras são cadastradas em Fiscal › Impostos e certificado, na aba de regras por NCM."],
  ["local_embarque", "Informar local de embarque na NF-e", "Na saída com destino ao exterior, o ponto de saída da mercadoria do País (grupo exporta)."],
];

/** Recursos da NF-e que mudam o XML: nascem desligados e só quem administra a empresa liga. */
export function RecursosNFe() {
  const can = useCan();
  const admin = can("*");
  const qc = useQueryClient();
  const toast = useToast();
  const q = useRecursosNFe();
  const alterar = async (novo: Schemas["RecursosNFe"]) => {
    try {
      await api.call(api.client.PUT("/fiscal/recursos-nfe", { body: novo }));
      toast("Recurso da NF-e atualizado");
      await qc.invalidateQueries({ queryKey: ["fiscal-recursos-nfe"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(alterar);
  return (
    <section className="fsec" aria-label="Recursos da NF-e">
      <header>
        <h2>Recursos da NF-e</h2>
        <p>Desativados, a nota e o XML são gerados normalmente.{admin ? "" : " Apenas o administrador da empresa pode alterar."}</p>
      </header>
      {q.isError ? (
        <ErroCarregar q={q} oque="os recursos da NF-e" />
      ) : !q.data ? (
        <Spinner />
      ) : (
        RECURSOS.map(([k, titulo, texto]) => (
          <div className="cfg-row" key={k}>
            <div>
              <b>{titulo}</b>
              <small>{texto}</small>
            </div>
            <Switch checked={!!q.data[k]} disabled={!admin || ocupado} onChange={(v) => executar({ ...q.data, [k]: v })} label={titulo} />
          </div>
        ))
      )}
    </section>
  );
}
