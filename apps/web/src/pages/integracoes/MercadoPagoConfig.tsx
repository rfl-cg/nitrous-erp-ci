import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Button, Field, Select, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";

// MP-01: configuração do Mercado Pago na gaveta da Central: a conta bancária que representa a conta Mercado Pago (recebe as baixas dos
// links de pagamento e o extrato de repasses) e o botão de buscar o relatório de liberações para a conciliação.


export function MercadoPagoConfig() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const estado = useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")) });
  const contas = useQuery({ queryKey: ["fin-contas-mp"], queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias", { params: { query: {} } })), enabled: can("financeiro.auxiliares.ver") });
  const [conta, setConta] = useState("");
  const [ocupado, setOcupado] = useState("");
  const [resultado, setResultado] = useState<Schemas["MPRepasses"] | null>(null);
  useEffect(() => setConta(estado.data?.conta_bancaria_id ?? ""), [estado.data?.conta_bancaria_id]);
  const e = estado.data;
  // sem isto a falha sumia com a configuração, como se a conta não estivesse conectada (TD-ERRO-LISTAS-e)
  if (!e) return <ErroOpcoes q={estado} oque="a configuração do Mercado Pago" />;
  if (!e.conectado) return null;
  const podeRepasses = can("integracoes.mercadopago.repasses");

  async function salvar() {
    setOcupado("salvar");
    try {
      await api.call(api.client.PUT("/financeiro/mercado-pago/config", { body: { conta_bancaria_id: conta || null } }));
      toast("Conta dos repasses salva.");
      await qc.invalidateQueries({ queryKey: ["mp-estado"] });
    } catch (x) {
      toast(msgErro(x, "Não foi possível salvar."), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function buscar() {
    setOcupado("repasses");
    try {
      const r = await api.call(api.client.POST("/financeiro/mercado-pago/repasses", { body: {} }));
      setResultado(r);
      toast(r.mensagem);
      await qc.invalidateQueries({ queryKey: ["mp-estado"] });
      await qc.invalidateQueries({ queryKey: ["integracoes"] });
    } catch (x) {
      toast(msgErro(x, "Não foi possível buscar os repasses."), "erro");
    } finally {
      setOcupado("");
    }
  }
  const itens = (contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }));
  return (
    <div className="int-form" data-testid="mp-config">
      <h5>Link de pagamento e repasses</h5>
      {!e.aviso_pronto && (
        <div className="int-callout warn" role="status">
          <div>
            <b>O Mercado Pago não consegue avisar os pagamentos</b>A API precisa de um endereço público em https (NITROUS_PUBLIC_API_URL). Sem ele, o Nitrous confere os links em aberto a cada 10 minutos.
          </div>
        </div>
      )}
      <Field label="Conta bancária do Mercado Pago" hint="Cadastre uma conta «Mercado Pago» em Financeiro › Contas bancárias. Ela recebe as baixas dos links de pagamento e o extrato dos repasses.">
        <Select value={conta} onChange={(ev) => setConta(ev.target.value)} placeholder="Nenhuma (não importar repasses)" options={itens} disabled={!podeRepasses} data-testid="mp-conta" />
        <ErroOpcoes q={contas} oque="as contas bancárias" />
      </Field>
      {podeRepasses && (
        <div className="int-acts">
          <Button className="primary" onClick={salvar} carregando={ocupado === "salvar"} disabled={conta === (e.conta_bancaria_id ?? "")} data-testid="mp-salvar-conta">
            Salvar conta
          </Button>
          <Button onClick={buscar} carregando={ocupado === "repasses"} disabled={!e.conta_bancaria_id} data-testid="mp-buscar-repasses">
            Buscar repasses agora
          </Button>
        </div>
      )}
      {e.ultimo_repasse && <p className="int-hint">Última sincronização: {dataHoraBR(e.ultimo_repasse)}. Os repasses entram em Financeiro › Conciliação como um extrato da conta escolhida.</p>}
      {resultado && (
        <p className="int-hint" data-testid="mp-repasses-resultado">
          {resultado.mensagem}
        </p>
      )}
    </div>
  );
}
