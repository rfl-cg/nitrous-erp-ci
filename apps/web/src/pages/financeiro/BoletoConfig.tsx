import { msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { api, useCan } from "../../lib/session";
import { Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { AvisoHomologacao, useBoletoBancos } from "./boletoComum";
import { errosDe, OQUE, useFinContas } from "./comum";
import { digits } from "../../lib/format";
import { n2 } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";

type Cfg = Schemas["BoletoConfigInput"];

const ESPECIES = [
  { value: "DM", label: "DM · Duplicata mercantil" },
  { value: "DS", label: "DS · Duplicata de serviço" },
  { value: "NP", label: "NP · Nota promissória" },
  { value: "RC", label: "RC · Recibo" },
];

const rotuloFormato = (x: string) => (x === "api" ? "API do banco (boleto com Pix)" : x.replace("cnab", "CNAB "));

/** Configuração do boleto de uma forma de pagamento (banco, layout, carteira, convênio, instruções). Salva por conta própria. */
/** `embutido`: dentro de outra janela que já avisa das contas bancárias (a da forma de pagamento), sem repetir a faixa. */
export function BoletoConfigForm({ formaId, contaPadrao, embutido }: { formaId: string; contaPadrao?: string; embutido?: boolean }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const bancos = useBoletoBancos();
  const contas = useFinContas();
  const cfg = useQuery({ queryKey: ["fin-boleto-config", formaId], queryFn: () => api.call(api.client.GET("/financeiro/formas-pagamento/{id}/boleto", { params: { path: { id: formaId } } })) });
  const chave = `fin-boleto-cfg:${formaId}`;
  const [f, setF] = useEstadoDaTela<Cfg | null>(`${chave}:f`, null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [alterado, setAlterado] = useEstadoDaTela(`${chave}:alterado`, false);
  const alterar = (novo: Cfg) => {
    setAlterado(true);
    setF(novo);
  };

  useEffect(() => {
    const c = cfg.data;
    if (!c || alterado) return;
    setF({
      versao: c.atualizado_em,
      conta_bancaria_id: c.conta_bancaria_id ?? contaPadrao ?? "",
      banco: c.banco || "",
      formato: (c.formato || "cnab240") as Cfg["formato"],
      carteira: c.carteira,
      variacao: c.variacao,
      convenio: c.convenio,
      especie: c.especie as Cfg["especie"],
      aceite: c.aceite,
      dias_protesto: c.dias_protesto,
      instrucao1: c.instrucao1,
      instrucao2: c.instrucao2,
    });
  }, [cfg.data, contaPadrao, alterado, setF]);

  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(chave, async () => {
    if (!f) return;
    setErros({});
    try {
      const salvo = await api.call(api.client.PUT("/financeiro/formas-pagamento/{id}/boleto", { params: { path: { id: formaId } }, body: f }));
      qc.setQueryData(["fin-boleto-config", formaId], salvo);
      setAlterado(false);
      toast("Configuração do boleto salva");
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        await cfg.refetch();
        setAlterado(false);
      });
      if (acao && e instanceof ApiError) {
        toast(e.message, "erro", acao);
        return;
      }
      const m = errosDe(e);
      setErros(m);
      if (m._) toast(m._ ?? msgErroSimples(e), "erro");
      else irParaErro();
    }
  });

  // sem isto a falha deixava o Spinner girando para sempre (TD-ERRO-LISTAS-d)
  const falhou = !cfg.data && estadoDaLista(cfg, false) === "erro" ? cfg : !bancos.data && estadoDaLista(bancos, false) === "erro" ? bancos : null;
  if (falhou)
    return (
      <div className="bol-cfg" data-testid="boleto-config">
        <h3>Configuração do boleto</h3>
        <ErroCarregar q={falhou} oque={falhou === cfg ? "a configuração do boleto" : "as instituições financeiras"} />
      </div>
    );
  if (cfg.isLoading || !f || !bancos.data) return <Spinner />;
  const editavel = can("financeiro.auxiliares.editar");
  const banco = bancos.data.find((b) => b.codigo === f.banco);
  const formatos = banco?.formatos ?? [];

  const escolherBanco = (codigo: string) => {
    const b = bancos.data?.find((x) => x.codigo === codigo);
    alterar({ ...f, banco: codigo, formato: (b?.formatos[0] ?? f.formato) as Cfg["formato"] });
  };
  const c = cfg.data;
  return (
    <div className="bol-cfg" data-testid="boleto-config">
      <h3>Configuração do boleto</h3>
      <p>Selecione a instituição financeira e o layout do arquivo. Multa e juros de mora seguem esta forma de pagamento ({n2(c?.juros_multa_pct ?? 0)}% e {n2(c?.juros_mora_pct ?? 0)}%).</p>
      <AvisoHomologacao texto={c?.configurado ? c.aviso : banco?.homologado === false && banco.formatos.length ? banco.observacao : undefined} />
      <div className="fgrid g4">
        <Field label="Instituição financeira" req error={erros.banco}>
          <Select
            value={f.banco}
            onChange={(e) => escolherBanco(e.target.value)}
            placeholder="Selecione"
            disabled={!editavel}
            data-testid="boleto-banco"
            options={bancos.data.map((b) => ({ value: b.codigo, label: `${b.codigo} · ${b.nome}${b.formatos.length ? "" : " (layout ainda não disponível)"}` }))}
          />
        </Field>
        <Field label="Layout do arquivo" req error={erros.formato}>
          <Select value={f.formato} onChange={(e) => alterar({ ...f, formato: e.target.value as Cfg["formato"] })} disabled={!editavel || formatos.length === 0} options={(formatos.length ? formatos : ["cnab240", "cnab400"]).map((x) => ({ value: x, label: rotuloFormato(x) }))} data-testid="boleto-formato" />
        </Field>
        <Field label="Conta bancária" req error={erros.conta_bancaria_id} hint="Agência e conta são obtidas dela">
          <Select value={f.conta_bancaria_id} onChange={(e) => alterar({ ...f, conta_bancaria_id: e.target.value })} placeholder="Selecione" disabled={!editavel} options={(contas.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))} data-testid="boleto-conta" />
          {!embutido && <ErroApoio consultas={[[contas, OQUE.contas]]} />}
        </Field>
        {f.formato !== "api" && (<>
        <Field label="Carteira" req error={erros.carteira}>
          <Input value={f.carteira} onChange={(e) => alterar({ ...f, carteira: e.target.value })} disabled={!editavel} data-testid="boleto-carteira" />
        </Field>
        <Field label="Convênio / código do cedente" error={erros.convenio} hint="Banco do Brasil: convênio de 7 dígitos">
          <Input className="mono" value={f.convenio ?? ""} onChange={(e) => alterar({ ...f, convenio: e.target.value })} disabled={!editavel} data-testid="boleto-convenio" />
        </Field>
        <Field label="Variação da carteira" error={erros.variacao} hint="Banco do Brasil: 019">
          <Input value={f.variacao ?? ""} onChange={(e) => alterar({ ...f, variacao: e.target.value })} disabled={!editavel} />
        </Field>
        <Field label="Espécie do documento" error={erros.especie}>
          <Select value={f.especie ?? "DM"} onChange={(e) => alterar({ ...f, especie: e.target.value as Cfg["especie"] })} options={ESPECIES} disabled={!editavel} />
        </Field>
        <Field label="Dias para protesto" error={erros.dias_protesto} hint="0 = não protestar">
          <Input inputMode="numeric" value={String(f.dias_protesto ?? 0)} onChange={(e) => alterar({ ...f, dias_protesto: Math.min(99, Number(digits(e.target.value)) || 0) })} disabled={!editavel} />
        </Field>
        </>)}
        <Field label="Instrução 1" span={2} error={erros.instrucao1}>
          <Input value={f.instrucao1 ?? ""} onChange={(e) => alterar({ ...f, instrucao1: e.target.value })} placeholder="Não receber após o vencimento" disabled={!editavel} maxLength={40} />
        </Field>
        <Field label="Instrução 2" span={2} error={erros.instrucao2}>
          <Input value={f.instrucao2 ?? ""} onChange={(e) => alterar({ ...f, instrucao2: e.target.value })} placeholder="Cobrar juros e multa de mora" disabled={!editavel} maxLength={40} />
        </Field>
      </div>
      {f.formato !== "api" && <div className="fin-bool" style={{ marginTop: 10 }}>
        <label>
          <input type="checkbox" checked={!!f.aceite} onChange={(e) => alterar({ ...f, aceite: e.target.checked })} disabled={!editavel} />
          Aceite
        </label>
      </div>}
      {(c?.pendencias?.length ?? 0) > 0 && c?.configurado && (
        <ul className="bol-pend" data-testid="boleto-pendencias">
          {c.pendencias.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      )}
      {c?.configurado && c.pendencias.length === 0 && <p className="bol-ok">Configuração completa: boletos já podem ser gerados com esta forma.</p>}
      {editavel && (
        <div style={{ marginTop: 10 }}>
          <button type="button" className="btn" onClick={salvar} disabled={salvando} data-testid="boleto-salvar-config">
            Salvar configuração do boleto
          </button>
        </div>
      )}
    </div>
  );
}
