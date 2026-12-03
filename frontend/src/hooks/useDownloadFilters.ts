import { useEffect, useState } from "react";
import { normalizePackageType, type PackageType } from "@/utils/packageType";
import { usesWine } from "@/utils/platform";

type DownloadFilters = {
  type: "all" | "Release" | "Preview" | "Beta";
  packageType: PackageType | "all";
  status: "all" | "downloaded" | "not_downloaded";
  loader: "all" | "levilamina";
};

const STORAGE_KEY = "download.filters";

function readFilters(isWine: boolean): DownloadFilters {
  let saved: Partial<DownloadFilters> = {};
  try {
    saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || "{}") || {};
  } catch {}
  const savedType =
    saved.type === "all" || saved.type === "Preview" || (!isWine && saved.type === "Beta")
      ? saved.type
      : "Release";
  return {
    type: savedType,
    packageType: isWine
      ? "gdk"
      : saved.packageType === "all"
        ? "all"
        : normalizePackageType(saved.packageType),
    status:
      saved.status === "downloaded" || saved.status === "not_downloaded"
        ? saved.status
        : "all",
    loader: saved.loader === "levilamina" ? "levilamina" : "all",
  };
}

export function useDownloadFilters() {
  const isWine = usesWine();
  const [initial] = useState(() => readFilters(isWine));
  const [typeFilter, setTypeFilterState] = useState(initial.type);
  const [statusFilter, setStatusFilter] = useState(initial.status);
  const [llFilter, setLlFilter] = useState(initial.loader);
  const [packageFilter, setPackageFilterState] = useState(initial.packageType);

  const setTypeFilter = (next: DownloadFilters["type"]) => {
    setTypeFilterState(isWine && next === "Beta" ? "Release" : next);
  };

  const setPackageFilter = (next: DownloadFilters["packageType"]) => {
    setPackageFilterState(isWine ? "gdk" : next);
  };

  useEffect(() => {
    try {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          type: typeFilter,
          status: statusFilter,
          loader: llFilter,
          packageType: packageFilter,
        }),
      );
    } catch {}
  }, [typeFilter, statusFilter, llFilter, packageFilter]);

  return {
    typeFilter,
    setTypeFilter,
    statusFilter,
    setStatusFilter,
    llFilter,
    setLlFilter,
    packageFilter,
    setPackageFilter,
  };
}
