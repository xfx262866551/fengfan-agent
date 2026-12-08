"""ERP 适配器抽象基类与公共结构辅助函数。"""

from __future__ import annotations

from abc import ABC, abstractmethod
from datetime import date
from typing import Any, Callable, NamedTuple
import urllib.error
import urllib.parse
import urllib.request


class ERPAdapterError(RuntimeError):
    """ERP 适配器配置缺失、鉴权失败或上游接口异常。"""


class _NoRedirectHandler(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # noqa: ANN001
        return None


_NO_REDIRECT_OPENER = urllib.request.build_opener(_NoRedirectHandler())
_MAX_ERP_RESPONSE_BYTES = 8 * 1024 * 1024


def _redact_url_for_error(url: str) -> str:
    try:
        p = urllib.parse.urlsplit(url)
        host = p.hostname or ""
        if p.port:
            host = f"{host}:{p.port}"
        return urllib.parse.urlunsplit((p.scheme, host, p.path, "", ""))
    except Exception:
        return "<redacted-url>"


class HTTPResponse(NamedTuple):
    """轻量 HTTP 响应载体，便于适配器和单测使用可插拔 Transport。"""

    status: int
    headers: dict[str, str]
    body: bytes


TransportCallable = Callable[[str, str, dict[str, str], bytes | None, float], HTTPResponse]


def default_http_transport(
    method: str,
    url: str,
    headers: dict[str, str],
    body: bytes | None,
    timeout: float,
) -> HTTPResponse:
    """基于标准库 urllib.request 的默认 HTTP 调用器（禁止跟随重定向以防凭据外泄）。"""
    req = urllib.request.Request(url=url, data=body, headers=headers, method=method.upper())
    try:
        with _NO_REDIRECT_OPENER.open(req, timeout=timeout) as resp:
            raw_headers = {k: v for k, v in resp.headers.items()}
            set_cookies = resp.headers.get_all("Set-Cookie")
            if set_cookies:
                raw_headers["Set-Cookie"] = "; ".join(set_cookies)
            return HTTPResponse(
                status=resp.status,
                headers=raw_headers,
                body=resp.read(_MAX_ERP_RESPONSE_BYTES),
            )
    except urllib.error.HTTPError as exc:
        err_headers = {k: v for k, v in exc.headers.items()} if exc.headers else {}
        return HTTPResponse(
            status=exc.code,
            headers=err_headers,
            body=exc.read(_MAX_ERP_RESPONSE_BYTES),
        )
    except urllib.error.URLError as exc:
        raise ERPAdapterError(
            f"ERP HTTP request failed ({_redact_url_for_error(url)}): {exc.reason}"
        ) from exc


def parse_iso_date(raw: str) -> date | None:
    """解析 YYYY-MM-DD（或带时间前缀的 ISO 日期），失败返回 None。"""
    s = (raw or "").strip()
    if len(s) >= 10:
        s = s[:10]
    try:
        return date.fromisoformat(s)
    except ValueError:
        return None


def summarize_ar_ap(
    items: list[dict[str, Any]],
    kind: str = "all",
    counterparty: str = "",
) -> dict[str, Any]:
    """把规范化后的 AR/AP 明细聚合为统一结构。"""
    wanted_kind = (kind or "all").strip().lower()
    if wanted_kind not in ("all", "ar", "ap"):
        raise ValueError(f"unsupported ar/ap kind: {kind!r}; expected all/ar/ap")

    cp_filter = (counterparty or "").strip().lower()
    filtered: list[dict[str, Any]] = []
    for item in items:
        item_kind = str(item.get("kind", "")).strip().lower()
        if wanted_kind != "all" and item_kind != wanted_kind:
            continue
        if cp_filter and cp_filter not in str(item.get("counterparty_name", "")).lower():
            continue
        filtered.append(item)

    def _agg(target_kind: str) -> dict[str, Any]:
        subset = [x for x in filtered if str(x.get("kind", "")).strip().lower() == target_kind]
        overdue_items = [
            x
            for x in subset
            if float(x.get("unsettled_amount", 0) or 0) > 0 and int(x.get("overdue_days", 0) or 0) > 0
        ]
        return {
            "count": len(subset),
            "total_amount": round(sum(float(x.get("total_amount", 0) or 0) for x in subset), 2),
            "unsettled_amount": round(sum(float(x.get("unsettled_amount", 0) or 0) for x in subset), 2),
            "overdue_count": len(overdue_items),
            "overdue_amount": round(
                sum(float(x.get("unsettled_amount", 0) or 0) for x in overdue_items), 2
            ),
            "items": subset,
        }

    ar_summary = _agg("ar")
    ap_summary = _agg("ap")
    return {
        "kind": wanted_kind,
        "counterparty_filter": counterparty.strip(),
        "currency": "CNY",
        "receivable": ar_summary,
        "payable": ap_summary,
        "total_unsettled_receivable": ar_summary["unsettled_amount"],
        "total_unsettled_payable": ap_summary["unsettled_amount"],
        "net_position": round(ar_summary["unsettled_amount"] - ap_summary["unsettled_amount"], 2),
        "items": filtered,
    }


class ERPAdapter(ABC):
    """标准 ERP 适配器抽象接口（所有真实厂商与 Mock 共用统一契约）。"""

    @abstractmethod
    def adapter_status(self) -> dict[str, Any]:
        """返回当前适配器模式、目标厂商及配置/连通就绪状态。"""

    @abstractmethod
    def query_inventory(
        self,
        keyword: str = "",
        warehouse: str = "",
        low_stock_only: bool = False,
    ) -> list[dict[str, Any]]:
        """查询物料即时库存、可用库存与安全库存水位。"""

    @abstractmethod
    def query_sales_orders(
        self,
        status: str = "",
        customer: str = "",
        overdue_only: bool = False,
    ) -> list[dict[str, Any]]:
        """查询销售订单列表与交付/回款状态。"""

    @abstractmethod
    def query_purchase_orders(
        self,
        status: str = "",
        supplier: str = "",
    ) -> list[dict[str, Any]]:
        """查询采购订单列表与供应商履约进度。"""

    @abstractmethod
    def query_ar_ap_summary(
        self,
        kind: str = "all",
        counterparty: str = "",
    ) -> dict[str, Any]:
        """查询应收/应付账款汇总、未核销余额及逾期台账。"""

    @abstractmethod
    def create_purchase_requisition_draft(
        self,
        material_code: str,
        qty: float,
        need_date: str,
        reason: str,
        requester: str = "",
    ) -> dict[str, Any]:
        """在 ERP 中创建采购申请草稿（只保存草稿，绝不自动提交审核）。"""
