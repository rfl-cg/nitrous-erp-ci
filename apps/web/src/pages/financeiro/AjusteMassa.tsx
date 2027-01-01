import { msgErro } from "../../lib/erro";
import { plural } from "../../lib/format";
import { somaMesesISO } from "../../lib/datas";
import type { Schemas } from "@nitrous/api-client";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
import { dataBRd } from "../estoque/comum";
import { api } from "../../lib/session";
import { Field, Input, Modal, Select, useToast } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { contasDoPlano, OQUE, ROTA, useFinPlano, useFinSituacoes, type Lanc, type Tipo } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { SelectBusca } from "../../ui/SelectBusca";

const SEM_CENTRO = "__sem_centro";

/** GAP-03: ajusta categoria, centro de custo, vencimento e situação de vários lançamentos; cada um é conferido sozinho e o resultado mostra quem ficou de fora. */
export function AjusteMassaModal({ tipo, ids, onClose, onDone }: { tipo: Tipo; ids: string[]; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const plano = useFinPlano();
  const centros = useCentros();
  const situacoes = useFinSituacoes();
  const celular = useModoUI() === "celular";
  const [f, setF] = useEstadoDaTela(`fin-ajuste:${tipo}:f`, { plano: "", centro: "", vencimento: "", situacao: "" });
  const [res, setRes] = useEstadoDaTela<Schemas["LancamentoAjusteResultado"] | null>(`fin-ajuste:${tipo}:res`, null);
  const set = (k: keyof typeof f, v: string) => setF({ ...f, [k]: v });
  const nada = !f.plano && !f.centro && !f.vencimento && !f.situacao;
  const fecharLimpo = () => {
    setF({ plano: "", centro: "", vencimento: "", situacao: "" });
    setRes(null);
    onClose();
  };
  const guarda = useFecharComPergunta(celular && !nada && !res, fecharLimpo);

  const { executar: aplicar, ocupado } = useAcaoUnicaDaTela(`fin-ajuste:${tipo}:aplicar`, async () => {
    try {
      const r = await api.call(
        api.client.POST(`${ROTA[tipo]}/ajustar-em-massa` as "/financeiro/contas-a-pagar/ajustar-em-massa", {
          body: {
            ids,
            plano_conta_id: f.plano || undefined,
            centro_custo_id: f.centro && f.centro !== SEM_CENTRO ? f.centro : undefined,
            limpar_centro_custo: f.centro === SEM_CENTRO || undefined,
            vencimento: f.vencimento || undefined,
            situacao_id: f.situacao || undefined,
          },
        }),
      );
      setRes(r);
      if (r.atualizados > 0) {
        setF({ plano: "", centro: "", vencimento: "", situacao: "" });
        onDone();
      }
      if (r.recusados === 0) toast(`${r.atualizados} ${plural(r.atualizados, "lançamento ajustado", "lançamentos ajustados")}`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível ajustar."), "erro");
    }
  });

  const recusados = (res?.itens ?? []).filter((i) => !i.ok);
  return (
    <Modal
      open
      onClose={guarda.pedir}
      title={`Ajustar ${ids.length} ${plural(ids.length, "lançamento", "lançamentos")} em massa`}
      wide
      footer={
        res ? (
          <button className="btn primary" onClick={fecharLimpo} data-testid="ajuste-fechar">
            Fechar
          </button>
        ) : (
          <>
            <button className="btn ghost" onClick={guarda.pedir}>
              Cancelar
            </button>
            <button className="btn primary" onClick={aplicar} disabled={ocupado || nada} data-testid="ajuste-aplicar">
              {ocupado ? "Aplicando…" : "Aplicar aos selecionados"}
            </button>
          </>
        )
      }
    >
      <span ref={guarda.ref} hidden />
      {guarda.node}
      {res ? (
        <div data-testid="ajuste-resultado">
          <p>
            <b style={{ color: "var(--success)" }}>{res.atualizados} {plural(res.atualizados, "ajustado", "ajustados")}</b>
            {res.recusados > 0 && (
              <>
                {" "}
                · <b style={{ color: "var(--danger)" }}>{res.recusados} ficaram como estavam</b>
              </>
            )}
          </p>
          {recusados.length > 0 && (
            <div className="table-wrap" style={{ maxHeight: 320, overflow: "auto" }}>
              <table aria-label="Lançamentos recusados">
                <thead>
                  <tr>
                    <th>Nº</th>
                    <th>Motivo</th>
                  </tr>
                </thead>
                <tbody>
                  {recusados.map((i) => (
                    <tr key={i.id}>
                      <td className="num">{i.numero || "—"}</td>
                      <td>{i.erro}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      ) : (
        <>
          <p className="muted" style={{ marginTop: 0 }}>
            Apenas os campos preenchidos são alterados; os demais são mantidos. Período fechado, situação que bloqueia a edição, boleto ativo e lançamentos de venda, compra ou transferência não são alterados e aparecem no resultado.
          </p>
          <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros], [situacoes, OQUE.situacoes]]} />
          <div className="fgrid g2">
            <Field label="Categoria (plano de contas)">
              <SelectBusca value={f.plano} onChange={(e) => set("plano", e.target.value)} placeholder="Não alterar" options={contasDoPlano(plano.data, tipo).map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} />
            </Field>
            <Field label="Centro de custo">
              <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Não alterar" options={[{ value: SEM_CENTRO, label: "Sem centro de custo" }, ...(centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))]} />
            </Field>
            <Field label="Vencimento" hint={f.vencimento ? `Todos são alterados para ${dataBRd(f.vencimento)}` : undefined}>
              <Input type="date" value={f.vencimento} onChange={(e) => set("vencimento", e.target.value)} />
            </Field>
            <Field label="Situação" hint="Apenas situações pendentes; lançamento quitado não é alterado">
              <Select value={f.situacao} onChange={(e) => set("situacao", e.target.value)} placeholder="Não alterar" options={(situacoes.data ?? []).filter((s) => !s.quitado).map((s) => ({ value: s.id, label: s.nome }))} />
            </Field>
          </div>
        </>
      )}
    </Modal>
  );
}

/** Mesmo dia do mês seguinte (31/01 vira 28/02): sugestão de vencimento para a cópia. */
function mesSeguinte(iso: string) {
  const [a, m, d] = iso.split("-").map(Number);
  if (!a || !m || !d) return "";
  return somaMesesISO(iso, 1);
}

/** GAP-03: duplicar com novo vencimento. A cópia sai em aberto e sem baixas. */
export function DuplicarModal({ tipo, lanc, onClose, onDone }: { tipo: Tipo; lanc: Pick<Lanc, "id" | "numero" | "vencimento" | "descricao">; onClose: () => void; onDone: (novo: Schemas["Lancamento"]) => void }) {
  const toast = useToast();
  const celular = useModoUI() === "celular";
  const vencInicial = mesSeguinte(lanc.vencimento);
  const [venc, setVenc] = useEstadoDaTela(`fin-duplicar:${tipo}:${lanc.id}:venc`, vencInicial);
  const fecharLimpo = () => {
    setVenc(vencInicial);
    onClose();
  };
  const guarda = useFecharComPergunta(celular && venc !== vencInicial, fecharLimpo);
  const { executar: duplicar, ocupado } = useAcaoUnicaDaTela(`fin-duplicar:${tipo}:${lanc.id}`, async () => {
    try {
      const n = await api.call(
        api.client.POST(`${ROTA[tipo]}/{id}/duplicar` as "/financeiro/contas-a-pagar/{id}/duplicar", { params: { path: { id: lanc.id } }, body: venc ? { vencimento: venc } : {} }),
      );
      toast(`Duplicado como nº ${n.numero}`);
      guarda.liberar();
      setVenc(vencInicial);
      onDone(n);
    } catch (e) {
      toast(msgErro(e, "Não foi possível duplicar."), "erro");
    }
  });
  return (
    <Modal
      open
      onClose={guarda.pedir}
      title={`Duplicar o lançamento nº ${lanc.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={guarda.pedir}>
            Cancelar
          </button>
          <button className="btn primary" onClick={duplicar} disabled={ocupado} data-testid="duplicar-confirmar">
            {ocupado ? "Duplicando…" : "Duplicar"}
          </button>
        </>
      }
    >
      <span ref={guarda.ref} hidden />
      {guarda.node}
      <p className="muted" style={{ marginTop: 0 }}>
        {lanc.descricao}: a cópia tem os mesmos dados, fica em aberto e não inclui as baixas.
      </p>
      <Field label="Vencimento da cópia" hint="Vazio = o mesmo vencimento do original">
        <Input type="date" value={venc} onChange={(e) => setVenc(e.target.value)} data-testid="duplicar-vencimento" />
      </Field>
    </Modal>
  );
}
