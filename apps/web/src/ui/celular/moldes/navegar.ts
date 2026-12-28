import { useNavigate, useRouter } from "@tanstack/react-router";

export const useIr = () => {
  const navegar = useNavigate();
  return (cena: string) => void navegar({ to: "/$cena", params: { cena } });
};
export const useVoltar = () => {
  const router = useRouter();
  return () => router.history.back();
};
