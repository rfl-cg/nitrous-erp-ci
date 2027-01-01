import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { useLojas } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import { Button, Field, Select, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";

// MP-01: configuração do Mercado Pago na gaveta da Central: a conta bancária que representa a conta Mercado Pago (recebe as baixas dos
// links de pagamento e o extrato de repasses) e o botão de buscar o relatório de liberações para a conciliação.


// MP-04: maquininha Point. Desligada até alguém ligar; as maquininhas fora do modo integrado (PDV) podem ser ativadas aqui.
function Point({ ativo }: { ativo: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const podeConfigurar = can("integracoes.configurar");
  const lojas = useLojas({ enabled: ativo && podeConfigurar });
  const [ocupado, setOcupado] = useState("");
  const terminais = useQuery({ queryKey: ["mp-point-terminais"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago/point/terminais")), enabled: ativo && podeConfigurar });

  async function rodar(nome: string, fn: () => Promise<unknown>, ok: string) {
    setOcupado(nome);
    try {
      await fn();
      toast(ok);
    } catch (x) {
      toast(msgErro(x, "Não foi possível concluir."), "erro");
    } finally {
      await qc.invalidateQueries({ queryKey: ["mp-estado"] });
      await qc.invalidateQueries({ queryKey: ["mp-point-terminais"] });
      setOcupado("");
    }
  }
  return (
    <div data-testid="mp-point-config" style={{ display: "grid", gap: 10 }}>
      <h5>Maquininha Point</h5>
      <p className="int-hint">Cobra o saldo de uma conta a receber no aparelho. A venda aprovada é registrada em Conciliação de cartões, onde ocorre a baixa com a taxa.</p>
      {podeConfigurar && (
        <div className="int-acts">
          <Button
            className={ativo ? "" : "primary"}
            carregando={ocupado === "ligar"}
            onClick={() => rodar("ligar", () => api.call(api.client.PUT("/financeiro/mercado-pago/point/config", { body: { ativo: !ativo } })), ativo ? "Maquininha desativada." : "Maquininha ativada.")}
            data-testid="mp-point-ligar"
          >
            {ativo ? "Desativar maquininha" : "Ativar maquininha"}
          </Button>
        </div>
      )}
      {ativo && podeConfigurar && (
        <>
          <ErroOpcoes q={terminais} oque="as maquininhas" />
          {terminais.data?.length === 0 && <p className="int-hint">Nenhuma maquininha na conta. Associe o aparelho no app do Mercado Pago.</p>}
          <ErroOpcoes q={lojas} oque="as lojas" />
          {terminais.data?.map((t) => (
            <div key={t.id} data-testid="mp-point-aparelho" style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
              <span style={{ overflowWrap: "anywhere" }}>
                <b>{t.id.replace("__", " · ")}</b> <small className="muted">{t.integrado ? "Modo integrado" : "Fora do modo integrado"}</small>
              </span>
              {/* sem loja, a maquininha serve a todas; o campo só aparece quando há o que escolher */}
              {((lojas.data?.length ?? 0) > 1 || !!t.loja_id) && (
                <Field label="Loja">
                  <Select
                    value={t.loja_id ?? ""}
                    disabled={!!ocupado}
                    onChange={(e) =>
                      rodar(`loja-${t.id}`, () => api.call(api.client.PUT("/financeiro/mercado-pago/point/terminais/loja", { body: { terminal_id: t.id, loja_id: e.target.value || null } })), "Loja da maquininha salva.")
                    }
                    options={[{ value: "", label: "Todas as lojas" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
                    data-testid="mp-point-loja"
                  />
                </Field>
              )}
              {!t.integrado && (
                <Button
                  carregando={ocupado === t.id}
                  onClick={() => rodar(t.id, () => api.call(api.client.POST("/financeiro/mercado-pago/point/terminais/integrar", { body: { terminal_id: t.id } })), "Modo integrado ativado: reinicie a maquininha.")}
                  data-testid="mp-point-integrar"
                >
                  Ativar modo integrado
                </Button>
              )}
            </div>
          ))}
        </>
      )}
    </div>
  );
}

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
            <b>O Mercado Pago não consegue notificar os pagamentos</b>A API precisa de um endereço público em https (NITROUS_PUBLIC_API_URL). Sem ele, o Nitrous confere os links em aberto a cada 10 minutos.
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
      {e.ultimo_repasse && <p className="int-hint">Última sincronização: {dataHoraBR(e.ultimo_repasse)}. Os repasses são importados em Financeiro › Conciliação como um extrato da conta selecionada.</p>}
      {resultado && (
        <p className="int-hint" data-testid="mp-repasses-resultado">
          {resultado.mensagem}
        </p>
      )}
      <Point ativo={e.point_ativo} />
    </div>
  );
}
