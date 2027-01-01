// Hooks e componente de pergunta compartilhados da execução no ponto de venda (`/campo/execucao/$clienteId`).
// Usados por `Execucao.tsx` (tablet/computador) e `ExecucaoCelular.tsx` (celular, desenho `visita.webp`, CEL-07).
// Preserva as chaves e filas de `exec-local.ts` (`exec:{cliente}:{campanha}`, `tipo: "execucao"`, `"execucao-foto"`).
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { apagarRascunho, contas, enfileirarExecucao, faltando, fotoParaFila, gravarRascunho, lerRascunho, MAX_FOTOS, novaFoto, novoRascunho, type Campanha, type ItemExec, type RascunhoExec, type RespostaLocal } from "./exec-local";
import { useRotaCampo } from "./rota-local";

const PRESENCA = [["presente", "Presente"], ["ausente", "Ausente"]] as const;

export function PerguntaExecucao({ i, r, onMudar }: { i: ItemExec; r: RespostaLocal | undefined; onMudar: (x: RespostaLocal) => void }) {
  const lb = <span className="lb">{i.texto}{i.obrigatorio && <em> obrigatório</em>}</span>;
  if (i.tipo === "presenca") {
    return (
      <div className="ex-chk" data-testid="ex-item" data-tipo="presenca">
        <span className="tx">{i.texto}{i.obrigatorio && <em> obrigatório</em>}</span>
        <div className="ex-seg" role="group" aria-label={i.texto}>
          {PRESENCA.map(([v, rot]) => (
            <button type="button" key={v} aria-pressed={r?.presenca === v} data-v={v} onClick={() => onMudar({ presenca: r?.presenca === v ? undefined : v })}>
              {rot}
            </button>
          ))}
        </div>
      </div>
    );
  }
  if (i.tipo === "preco" || i.tipo === "numero") {
    return (
      <label className="field ex-campo" data-testid="ex-item" data-tipo={i.tipo}>
        {lb}
        <span className="ex-num">
          {i.tipo === "preco" && <span>R$</span>}
          <input className="in" inputMode="decimal" placeholder={i.tipo === "preco" ? "0,00" : "0"} value={r?.valor_num ?? ""} onChange={(e) => onMudar({ valor_num: e.target.value.replace(/[^\d.,]/g, "").slice(0, 12) })} aria-label={i.texto} />
        </span>
      </label>
    );
  }
  const opcoes = i.tipo === "sim_nao" ? [["sim", "Sim"], ["nao", "Não"]] : i.opcoes.map((o) => [o, o]);
  return (
    <div className="field ex-campo" data-testid="ex-item" data-tipo={i.tipo}>
      {lb}
      <div className="ex-seg" role="group" aria-label={i.texto}>
        {opcoes.map(([v, rot]) => (
          <button type="button" key={v} aria-pressed={r?.valor_texto === v} onClick={() => onMudar({ valor_texto: r?.valor_texto === v ? undefined : v })}>
            {rot}
          </button>
        ))}
      </div>
    </div>
  );
}

export function useExecucaoCampo(clienteId: string, visita: string | undefined, nomeUrl: string) {
  const { data: me } = useMe();
  const e = me ? escopoDe(me) : undefined;
  const nav = useNavigate();
  const toast = useToast();
  const rede = useRede();
  const rotaCampo = useRotaCampo(e);
  const { rota, isLoading } = rotaCampo;
  const camps: Campanha[] = rota?.execucao ?? [];
  const [campId, setCampId] = useState("");
  const camp = camps.find((c) => c.id === campId) ?? camps[0];
  const [r, setR] = useState<RascunhoExec | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const foto = useRef<HTMLInputElement>(null);
  const nome = r?.cliente_nome || nomeUrl || rota?.clientes_360.find((c) => c.cliente_id === clienteId)?.nome || "Cliente";

  const dono = useRef<Escopo | null>(null);

  useEffect(() => {
    if (!e || !camp) return;
    let vivo = true;
    void lerRascunho(e, clienteId, camp.id).then((x) => {
      if (!vivo) return;
      dono.current = e;
      setR(x ?? novoRascunho(camp.id, { id: clienteId, nome }, visita));
    });
    return () => { vivo = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao trocar de pessoa, loja, campanha ou cliente
  }, [e?.user_id, e?.loja_id, camp?.id, clienteId]);

  useEffect(() => {
    if (dono.current && r) void gravarRascunho(dono.current, r);
  }, [r]);

  const muda = (id: string, x: RespostaLocal) => setR((a) => (a ? { ...a, respostas: { ...a.respostas, [id]: x } } : a));

  const tirar = async (f: File | undefined) => {
    if (!f || !r || r.fotos.length >= MAX_FOTOS) return;
    try {
      const url = await fotoParaFila(f);
      if (!url) return toast("Não foi possível reduzir esta foto para o tamanho permitido (600 KB). Tire a foto novamente, um pouco mais de longe.", "erro");
      setR((a) => (a ? { ...a, fotos: [...a.fotos, novaFoto(url)] } : a));
    } catch {
      toast("Não foi possível ler a foto.", "erro");
    }
  };

  const salvar = async (status: "rascunho" | "concluida") => {
    if (!e || !camp || !r || ocupado) return;
    setOcupado(true);
    try {
      const novo = await enfileirarExecucao(e, camp, r, status, nome);
      if (status === "rascunho") setR(novo);
      toast(status === "concluida" ? (rede.online ? "Execução concluída" : "Execução concluída · será enviada após a reconexão") : "Rascunho salvo");
      if (status === "concluida") void nav({ to: "/campo/rota" });
    } catch {
      toast("Não foi possível salvar neste aparelho.", "erro");
    } finally {
      setOcupado(false);
    }
  };

  const descartar = async () => {
    if (!e || !camp || !r) return;
    await apagarRascunho(e, r);
    setR(novoRascunho(camp.id, { id: clienteId, nome }, visita));
  };

  const c = camp && r ? contas(camp, r) : { total: 0, ausentes: 0, respondidos: 0 };
  const falta = camp && r ? faltando(camp, r) : [];
  const itensPres = camp ? camp.itens.filter((i) => i.tipo === "presenca") : [];
  const perguntas = camp ? camp.itens.filter((i) => i.tipo !== "presenca") : [];

  return { e, rede, rotaCampo, rota, isLoading, camps, camp, setCampId, r, setR, ocupado, foto, nome, muda, tirar, salvar, descartar, c, falta, itensPres, perguntas };
}
