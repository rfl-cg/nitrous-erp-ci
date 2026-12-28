import { msgErroLocal } from "../lib/erro";
import { Buildings, CaretUpDown, Check } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { api, session } from "../lib/session";
import { useArmazem } from "../lib/store-externo";
import { Popover, useToast } from "../ui/ui";
import { aquecerCortina, espera, trocando, trocarComCortina } from "./troca";

/**
 * Seletor de empresa do grupo econômico (EMP-02). Chunk à parte: a casca só o baixa quando o «quem sou eu» diz que a pessoa tem
 * 2 ou mais empresas; quem tem uma só não vê nada diferente no topo.
 */
export default function SeletorEmpresa({ empresa }: { empresa?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const ocupado = useArmazem(trocando); // TROCA-LOJA-62
  useEffect(aquecerCortina, []);
  // erro-silencioso: sem a lista o seletor só não aparece; o menu da conta (sair, senha, grupo) segue usável
  const { data } = useQuery({ queryKey: ["empresas-grupo"], queryFn: () => api.call(api.client.GET("/auth/empresas")), staleTime: 60_000 });
  const trocar = async (id: string, nome: string, fechar: () => void) => {
    fechar();
    try {
      await trocarComCortina({
        alvo: "empresa",
        nome,
        qc,
        aplicar: () => session.trocarEmpresa(id).then(() => true),
        // nada da empresa anterior fica em memória: as consultas fora da tela saem e as da tela (a casca, o «me» com a loja atual)
        // recomeçam e buscam de novo. Um qc.clear() tirava o cache, mas a casca montada seguia mostrando a empresa anterior.
        recarregar: async () => {
          qc.removeQueries({ type: "inactive" });
          const zeradas = qc.resetQueries(); // zera na hora; um pedido pendurado não segura a ida para o início
          await nav({ to: "/" });
          await zeradas;
        },
        // no celular o botão fica na conta, que fecha com a troca: o foco vai para o «Menu» da barra
        retorno: () => document.querySelector<HTMLElement>('[data-testid="trocar-empresa"]') ?? document.querySelector<HTMLElement>(".cs-base .cel-lugar:last-child"),
        semCortina: () => toast(`Empresa alterada para ${nome}`),
      });
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível trocar de empresa."));
    }
  };
  return (
    <Popover
      align="right"
      titulo="Suas empresas"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className="icon-btn" aria-label={`Trocar de empresa (atual: ${empresa ?? "…"})`} title="Trocar de empresa" aria-expanded={open} aria-busy={ocupado} disabled={ocupado} onClick={toggle} data-testid="trocar-empresa">
          <Buildings className="ic" />
          {ocupado ? <span className="spinner" aria-hidden /> : <CaretUpDown className="ic" style={{ width: 10, height: 10, color: "var(--text-3)" }} />}
        </button>
      )}
    >
      {(fechar) => (
        <>
          <div className="h">Suas empresas</div>
          {(data?.empresas ?? []).map((e) => (
            <button key={e.tenant_id} className="it" data-testid="empresa-do-grupo" onClick={() => (e.atual && !espera.obter() ? fechar() : void trocar(e.tenant_id, e.nome, fechar))} aria-current={e.atual || undefined}>
              <Buildings className="ic" />
              <div>{e.nome}</div>
              {e.atual && <Check className="ic chk" />}
            </button>
          ))}
        </>
      )}
    </Popover>
  );
}
