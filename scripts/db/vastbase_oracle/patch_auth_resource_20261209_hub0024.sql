-- Vastbase（Oracle 兼容模式 A）。已有库补丁：异步转发监控 hub0024。
-- 可重复执行（WHERE NOT EXISTS）。

INSERT INTO HUB_AUTH_RESOURCE (
  resourceId, tenantId, resourceName, resourceCode, resourceType,
  resourcePath, parentResourceId, resourceLevel, sortOrder, iconClass, language,
  resourceStatus, builtInFlag,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'hub0024', 'default', '异步转发', 'hub0024', 'MODULE',
       '/gateway/asyncForwardMonitor', 'group0020', 2, 5, 'CloudUploadOutline', 'zh-CN',
       'Y', 'Y', SYSDATE, 'system', SYSDATE, 'system', 'INIT_HUB0024', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = 'default' AND resourceId = 'hub0024');

INSERT INTO HUB_AUTH_RESOURCE (
  resourceId, tenantId, resourceName, resourceCode, resourceType,
  parentResourceId, resourceLevel, sortOrder, language,
  resourceStatus, builtInFlag,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'hub0024:view', 'default', '查看详情', 'hub0024:view', 'BUTTON',
       'hub0024', 3, 1, 'zh-CN', 'Y', 'Y', SYSDATE, 'system', SYSDATE, 'system', 'INIT_HUB0024_001', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = 'default' AND resourceId = 'hub0024:view');

INSERT INTO HUB_AUTH_RESOURCE (
  resourceId, tenantId, resourceName, resourceCode, resourceType,
  parentResourceId, resourceLevel, sortOrder, language,
  resourceStatus, builtInFlag,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'hub0024:search', 'default', '查询', 'hub0024:search', 'BUTTON',
       'hub0024', 3, 2, 'zh-CN', 'Y', 'Y', SYSDATE, 'system', SYSDATE, 'system', 'INIT_HUB0024_002', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = 'default' AND resourceId = 'hub0024:search');

INSERT INTO HUB_AUTH_RESOURCE (
  resourceId, tenantId, resourceName, resourceCode, resourceType,
  parentResourceId, resourceLevel, sortOrder, language,
  resourceStatus, builtInFlag,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'hub0024:resetQuery', 'default', '重置', 'hub0024:resetQuery', 'BUTTON',
       'hub0024', 3, 3, 'zh-CN', 'Y', 'Y', SYSDATE, 'system', SYSDATE, 'system', 'INIT_HUB0024_003', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = 'default' AND resourceId = 'hub0024:resetQuery');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_SUPER_ADMIN_hub0024', 'default', 'ROLE_SUPER_ADMIN', 'hub0024', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_SA', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_SUPER_ADMIN_hub0024');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_SUPER_ADMIN_hub0024_view', 'default', 'ROLE_SUPER_ADMIN', 'hub0024:view', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_SA', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_SUPER_ADMIN_hub0024_view');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_SUPER_ADMIN_hub0024_search', 'default', 'ROLE_SUPER_ADMIN', 'hub0024:search', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_SA', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_SUPER_ADMIN_hub0024_search');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_SUPER_ADMIN_hub0024_resetQuery', 'default', 'ROLE_SUPER_ADMIN', 'hub0024:resetQuery', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_SA', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_SUPER_ADMIN_hub0024_resetQuery');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_VIEWER_hub0024', 'default', 'ROLE_VIEWER', 'hub0024', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_VIEWER', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_VIEWER_hub0024');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_VIEWER_hub0024_view', 'default', 'ROLE_VIEWER', 'hub0024:view', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_VIEWER', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_VIEWER_hub0024_view');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_VIEWER_hub0024_search', 'default', 'ROLE_VIEWER', 'hub0024:search', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_VIEWER', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_VIEWER_hub0024_search');

INSERT INTO HUB_AUTH_ROLE_RESOURCE (
  roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime,
  addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
)
SELECT 'ROLE_RES_VIEWER_hub0024_resetQuery', 'default', 'ROLE_VIEWER', 'hub0024:resetQuery', 'ALLOW', 'system', SYSDATE,
       SYSDATE, 'system', SYSDATE, 'system', 'INIT_VIEWER', 1, 'Y'
FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = 'default' AND roleResourceId = 'ROLE_RES_VIEWER_hub0024_resetQuery');
