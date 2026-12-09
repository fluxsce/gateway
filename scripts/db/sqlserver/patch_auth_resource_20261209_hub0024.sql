-- SQL Server 方言。已有库补丁：异步转发监控 hub0024，以及超级管理员、只读角色授权。
-- 可重复执行（IF NOT EXISTS）。

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = N'default' AND resourceId = N'hub0024')
INSERT INTO HUB_AUTH_RESOURCE (resourceId, tenantId, resourceName, resourceCode, resourceType, resourcePath, parentResourceId, resourceLevel, sortOrder, iconClass, language, resourceStatus, builtInFlag, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'hub0024', N'default', N'异步转发', N'hub0024', N'MODULE', N'/gateway/asyncForwardMonitor', N'group0020', 2, 5, N'CloudUploadOutline', N'zh-CN', N'Y', N'Y', GETDATE(), N'system', GETDATE(), N'system', N'INIT_HUB0024', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = N'default' AND resourceId = N'hub0024:view')
INSERT INTO HUB_AUTH_RESOURCE (resourceId, tenantId, resourceName, resourceCode, resourceType, parentResourceId, resourceLevel, sortOrder, language, resourceStatus, builtInFlag, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'hub0024:view', N'default', N'查看详情', N'hub0024:view', N'BUTTON', N'hub0024', 3, 1, N'zh-CN', N'Y', N'Y', GETDATE(), N'system', GETDATE(), N'system', N'INIT_HUB0024_001', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = N'default' AND resourceId = N'hub0024:search')
INSERT INTO HUB_AUTH_RESOURCE (resourceId, tenantId, resourceName, resourceCode, resourceType, parentResourceId, resourceLevel, sortOrder, language, resourceStatus, builtInFlag, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'hub0024:search', N'default', N'查询', N'hub0024:search', N'BUTTON', N'hub0024', 3, 2, N'zh-CN', N'Y', N'Y', GETDATE(), N'system', GETDATE(), N'system', N'INIT_HUB0024_002', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_RESOURCE WHERE tenantId = N'default' AND resourceId = N'hub0024:resetQuery')
INSERT INTO HUB_AUTH_RESOURCE (resourceId, tenantId, resourceName, resourceCode, resourceType, parentResourceId, resourceLevel, sortOrder, language, resourceStatus, builtInFlag, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'hub0024:resetQuery', N'default', N'重置', N'hub0024:resetQuery', N'BUTTON', N'hub0024', 3, 3, N'zh-CN', N'Y', N'Y', GETDATE(), N'system', GETDATE(), N'system', N'INIT_HUB0024_003', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_SUPER_ADMIN_hub0024')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_SUPER_ADMIN_hub0024', N'default', N'ROLE_SUPER_ADMIN', N'hub0024', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_SA', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_SUPER_ADMIN_hub0024_view')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_SUPER_ADMIN_hub0024_view', N'default', N'ROLE_SUPER_ADMIN', N'hub0024:view', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_SA', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_SUPER_ADMIN_hub0024_search')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_SUPER_ADMIN_hub0024_search', N'default', N'ROLE_SUPER_ADMIN', N'hub0024:search', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_SA', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_SUPER_ADMIN_hub0024_resetQuery')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_SUPER_ADMIN_hub0024_resetQuery', N'default', N'ROLE_SUPER_ADMIN', N'hub0024:resetQuery', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_SA', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_VIEWER_hub0024')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_VIEWER_hub0024', N'default', N'ROLE_VIEWER', N'hub0024', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_VIEWER', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_VIEWER_hub0024_view')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_VIEWER_hub0024_view', N'default', N'ROLE_VIEWER', N'hub0024:view', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_VIEWER', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_VIEWER_hub0024_search')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_VIEWER_hub0024_search', N'default', N'ROLE_VIEWER', N'hub0024:search', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_VIEWER', 1, N'Y');

IF NOT EXISTS (SELECT 1 FROM HUB_AUTH_ROLE_RESOURCE WHERE tenantId = N'default' AND roleResourceId = N'ROLE_RES_VIEWER_hub0024_resetQuery')
INSERT INTO HUB_AUTH_ROLE_RESOURCE (roleResourceId, tenantId, roleId, resourceId, permissionType, grantedBy, grantedTime, addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag)
VALUES (N'ROLE_RES_VIEWER_hub0024_resetQuery', N'default', N'ROLE_VIEWER', N'hub0024:resetQuery', N'ALLOW', N'system', GETDATE(), GETDATE(), N'system', GETDATE(), N'system', N'INIT_VIEWER', 1, N'Y');
