"""Explicit OCR profile synchronization, outside latency-sensitive list requests."""

import os


def main():
    from common import settings

    settings.init_settings()
    from api.db.db_models import DB, Tenant
    from api.db.joint_services.tenant_model_service import (
        ensure_mineru_from_env,
        ensure_opendataloader_from_env,
        ensure_paddleocr_from_env,
    )

    with DB.connection_context():
        for tenant in Tenant.select():
            if os.environ.get("LIG_REMOTE_MODELS_ONLY", "false").lower() == "true":
                from api.db.joint_services.tenant_model_service import _set_ocr_profile_status
                from api.db.services.tenant_model_provider_service import TenantModelProviderService

                provider = TenantModelProviderService.get_by_tenant_id_and_provider_name(tenant.id, "PaddleOCR")
                if provider:
                    for name in ("paddleocr-from-env", "paddleocr-vl-from-env"):
                        _set_ocr_profile_status(provider, name, False)
                continue
            ensure_mineru_from_env(tenant.id)
            ensure_paddleocr_from_env(tenant.id)
            ensure_opendataloader_from_env(tenant.id)


if __name__ == "__main__":
    main()
