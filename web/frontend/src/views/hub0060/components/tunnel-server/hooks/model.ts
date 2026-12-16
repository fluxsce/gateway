/**
 * 隧道服务器管理模块 Model
 * 统一管理搜索表单、表格配置和数据状态
 */

import type { RsDataFormField } from '@/components/form/rs-data'
import type { RsSearchFormProps } from '@/components/form/rs-search'
import type { RsGridColumn, RsGridMenuConfig, RsGridPaginationConfig } from '@/components/rs-grid'
import { useModuleI18n } from '@/hooks/useModuleI18n'
import type { PageInfoObj } from '@/types/api'
import { RsTag, type RsTagVariant } from '@/ui'
import { formatDate } from '@/utils/format'
import { h, reactive, ref, watch } from 'vue'
import type { TunnelServer } from '../../../types'

/**
 * 隧道服务器表格配置（对齐 RsGrid Props 子集）。
 */
export interface TunnelServerGridConfig {
  columns: RsGridColumn<TunnelServer>[]
  selectable: boolean
  rowKey: string | ((row: TunnelServer) => string)
  height: string
  paginationConfig: RsGridPaginationConfig
  menuConfig: RsGridMenuConfig
}

/**
 * 获取服务器状态标签变体
 */
function getServerStatusVariant(status: string): RsTagVariant {
  const statusMap: Record<string, RsTagVariant> = {
    running: 'success',
    stopped: 'warning',
    error: 'danger',
  }
  return statusMap[status] || 'default'
}

/**
 * 隧道服务器管理 Model
 */
export function useTunnelServerModel() {
  const { t, locale } = useModuleI18n('hub0060')
  // ============= 数据状态 =============
  const moduleId = 'hub0060'
  /** 加载状态 */
  const loading = ref(false)

  /** 隧道服务器列表数据 */
  const tunnelServerList = ref<TunnelServer[]>([])

  /** 后端分页信息对象 */
  const pageInfo = ref<PageInfoObj | undefined>()

  function getServerStatusText(status: string): string {
    const statusMap: Record<string, string> = {
      running: t('options.status.running'),
      stopped: t('options.status.stopped'),
      error: t('options.status.error'),
    }
    return statusMap[status] || t('options.status.unknown')
  }

  // ============= 搜索表单配置 =============

  /** 搜索表单配置（符合 RsSearchFormProps 结构） */
  const searchFormConfig = reactive<Omit<RsSearchFormProps, 'moduleId'>>({
    fields: [],
    toolbarButtons: [],
    showSearchButton: true,
    showResetButton: true,
  })

  // ============= 数据编辑表单字段配置（供 RsDataFormModal 使用） =============
  const formTabs = reactive([
    { key: 'basic', label: '' },
    { key: 'network', label: '' },
    { key: 'security', label: '' },
    { key: 'advanced', label: '' },
    { key: 'other', label: '' },
  ])

  const formFields: RsDataFormField[] = [
    // ============= 基础配置 Tab =============
    {
      field: 'serverName',
      label: '服务器名称',
      type: 'input',
      placeholder: '请输入服务器名称',
      span: 12,
      tabKey: 'basic',
      required: true,
      primary: true,
      props: {
        maxlength: 100,
        showCount: true,
      },
      tips: '隧道路由服务器的唯一标识名称，用于区分不同的服务器实例',
    },
    {
      field: 'serverDescription',
      label: '服务器描述',
      type: 'textarea',
      placeholder: '请输入服务器描述',
      span: 24,
      tabKey: 'basic',
      props: {
        maxlength: 500,
        showCount: true,
        rows: 3,
      },
      tips: '服务器的详细描述信息，用于说明服务器的用途、部署位置等',
    },
    {
      field: 'controlAddress',
      label: '控制地址',
      type: 'input',
      placeholder: '请输入控制地址，如: 0.0.0.0',
      span: 12,
      tabKey: 'basic',
      required: true,
      defaultValue: '0.0.0.0',
      tips: '控制端口监听的IP地址。0.0.0.0 表示监听所有网络接口，127.0.0.1 表示仅本地访问',
    },
    {
      field: 'controlPort',
      label: '控制端口',
      type: 'number',
      placeholder: '请输入控制端口',
      span: 12,
      tabKey: 'basic',
      required: true,
      defaultValue: 7000,
      props: {
        min: 1,
        max: 65535,
      },
      tips: '接受客户端连接的控制端口。客户端通过此端口与服务器建立控制连接，用于认证、心跳和服务注册',
    },
    {
      field: 'dashboardPort',
      label: '管理面板端口',
      type: 'number',
      placeholder: '请输入管理面板端口',
      span: 12,
      tabKey: 'basic',
      defaultValue: 7500,
      props: {
        min: 1,
        max: 65535,
      },
      tips: '管理面板的访问端口，用于查看服务器状态、连接统计和性能指标',
    },

    // ============= 网络配置 Tab =============
    {
      field: 'vhostHttpPort',
      label: 'HTTP端口',
      type: 'number',
      placeholder: '虚拟主机HTTP端口',
      span: 12,
      tabKey: 'network',
      defaultValue: 80,
      props: {
        min: 1,
        max: 65535,
      },
      tips: '虚拟主机HTTP服务的监听端口。用于处理基于域名的HTTP隧道请求',
    },
    {
      field: 'vhostHttpsPort',
      label: 'HTTPS端口',
      type: 'number',
      placeholder: '虚拟主机HTTPS端口',
      span: 12,
      tabKey: 'network',
      defaultValue: 443,
      props: {
        min: 1,
        max: 65535,
      },
      tips: '虚拟主机HTTPS服务的监听端口。用于处理基于域名的HTTPS隧道请求，需要配置TLS证书',
    },
    {
      field: 'maxClients',
      label: '最大客户端数',
      type: 'number',
      placeholder: '请输入最大客户端数',
      span: 12,
      tabKey: 'network',
      required: true,
      defaultValue: 1000,
      props: {
        min: 1,
        max: 10000,
      },
      tips: '允许同时连接到服务器的最大客户端数量。超过此限制的新连接将被拒绝',
    },
    {
      field: 'maxPortsPerClient',
      label: '每客户端最大端口数',
      type: 'number',
      placeholder: '请输入每客户端最大端口数',
      span: 12,
      tabKey: 'network',
      defaultValue: 10,
      props: {
        min: 1,
        max: 1000,
      },
      tips: '单个客户端可以使用的最大端口数量。用于限制每个客户端可注册的服务数量',
    },
    {
      field: 'allowPorts',
      label: '允许的端口范围',
      type: 'input',
      placeholder: '例如: 10000-20000',
      span: 24,
      tabKey: 'network',
      tips: '格式: 10000-20000 或 10000,20000,30000',
    },

    // ============= 安全配置 Tab =============
    {
      field: 'tokenAuth',
      label: 'Token认证',
      type: 'select',
      span: 12,
      tabKey: 'security',
      defaultValue: 'Y',
      options: [
        { label: '启用', value: 'Y' },
        { label: '禁用', value: 'N' },
      ],
      tips: '启用Token认证后，客户端连接时必须提供正确的认证令牌，提高安全性',
    },
    {
      field: 'authToken',
      label: '认证Token',
      type: 'input',
      placeholder: '请输入认证Token',
      span: 12,
      tabKey: 'security',
      show: (formData: any) => formData?.tokenAuth === 'Y',
      props: {
        type: 'password',
        showPasswordOn: 'click',
      },
      tips: '客户端连接时使用的认证令牌。如果为空，系统将自动生成一个32位随机字符串',
    },
    {
      field: 'tlsEnable',
      label: '控制面 TLS',
      type: 'select',
      span: 12,
      tabKey: 'security',
      defaultValue: 'N',
      options: [
        { label: '启用', value: 'Y' },
        { label: '禁用', value: 'N' },
      ],
      tips: '加密隧道客户端与服务端之间的控制连接（及同端口数据连接）。不会自动让外网业务端口变成 HTTPS',
    },
    {
      field: 'tlsCertFileList',
      label: '服务端证书',
      type: 'file',
      span: 12,
      tabKey: 'security',
      show: (formData: any) => formData?.tlsEnable === 'Y',
      tips: '上传 PEM 证书（.crt/.pem/.cer）。控制面 TLS，以及动态服务 https / 对外端口 TLS 共用此证书',
      props: {
        showDownload: true,
        config: {
          accept: '.crt,.pem,.cer',
          max: 1,
          maxSize: 10 * 1024 * 1024,
          uploadText: '上传证书文件',
          uploadDescription: 'PEM 格式，单文件，最大 10MB',
        },
      },
    },
    {
      field: 'tlsKeyFileList',
      label: '服务端私钥',
      type: 'file',
      span: 12,
      tabKey: 'security',
      show: (formData: any) => formData?.tlsEnable === 'Y',
      tips: '上传与证书匹配的私钥（.key/.pem）。启用控制面 TLS 或动态对外 TLS 时必填',
      props: {
        showDownload: true,
        config: {
          accept: '.key,.pem',
          max: 1,
          maxSize: 10 * 1024 * 1024,
          uploadText: '上传私钥文件',
          uploadDescription: 'PEM 格式，单文件，最大 10MB',
        },
      },
    },
    {
      field: 'tlsCaFileList',
      label: 'CA 证书（可选）',
      type: 'file',
      span: 12,
      tabKey: 'security',
      show: (formData: any) => formData?.tlsEnable === 'Y',
      tips: '可选。用于后续双向 TLS / 自定义信任链；公有 CA 场景可留空',
      props: {
        showDownload: true,
        config: {
          accept: '.crt,.pem,.cer',
          max: 1,
          maxSize: 10 * 1024 * 1024,
          uploadText: '上传 CA 文件',
          uploadDescription: 'PEM 格式，可选',
        },
      },
    },

    // ============= 高级配置 Tab =============
    {
      field: 'heartbeatInterval',
      label: '心跳间隔(秒)',
      type: 'number',
      placeholder: '请输入心跳间隔',
      span: 12,
      tabKey: 'advanced',
      required: true,
      defaultValue: 30,
      props: {
        min: 5,
        max: 300,
      },
      tips: '服务器与客户端之间的心跳检测间隔时间。客户端会定期发送心跳消息以保持连接活跃',
    },
    {
      field: 'heartbeatTimeout',
      label: '心跳超时(秒)',
      type: 'number',
      placeholder: '请输入心跳超时',
      span: 12,
      tabKey: 'advanced',
      required: true,
      defaultValue: 90,
      props: {
        min: 10,
        max: 600,
      },
      tips: '心跳检测的超时时间。如果在此时间内未收到客户端心跳，服务器将认为客户端已断开连接',
    },
    {
      field: 'logLevel',
      label: '日志级别',
      type: 'select',
      placeholder: '请选择日志级别',
      span: 12,
      tabKey: 'advanced',
      defaultValue: 'info',
      options: [
        { label: 'Debug', value: 'debug' },
        { label: 'Info', value: 'info' },
        { label: 'Warn', value: 'warn' },
        { label: 'Error', value: 'error' },
      ],
      tips: '服务器日志记录的级别。Debug包含最详细的调试信息，Error仅记录错误信息',
    },

    // ============= 其他信息 Tab =============
    {
      field: 'noteText',
      label: '备注信息',
      type: 'textarea',
      placeholder: '请输入备注信息',
      span: 24,
      tabKey: 'other',
      props: {
        maxlength: 500,
        showCount: true,
        rows: 4,
      },
    },
    {
      field: 'addTime',
      label: '创建时间',
      type: 'datetime',
      span: 12,
      disabled: true,
      tabKey: 'other',
    },
    {
      field: 'addWho',
      label: '创建人',
      type: 'input',
      span: 12,
      disabled: true,
      tabKey: 'other',
    },
    {
      field: 'editTime',
      label: '修改时间',
      type: 'datetime',
      span: 12,
      disabled: true,
      tabKey: 'other',
    },
    {
      field: 'editWho',
      label: '修改人',
      type: 'input',
      span: 12,
      disabled: true,
      tabKey: 'other',
    },
    {
      field: 'activeFlag',
      label: '活动状态',
      type: 'select',
      span: 12,
      tabKey: 'other',
      defaultValue: 'Y',
      options: [
        { label: '活动', value: 'Y' },
        { label: '非活动', value: 'N' },
      ],
    },
  ]

  // ============= 表格配置 =============

  /** 表格配置（符合 RsGrid Props 结构，排除响应式数据） */
  const gridConfig = reactive<TunnelServerGridConfig>({
    columns: [],
    selectable: true,
    rowKey: (row) => `${row.tunnelServerId}::${row.tenantId}`,
    paginationConfig: {
      show: true,
      pageInfo: pageInfo as any,
      align: 'right',
    },
    menuConfig: {
      enabled: true,
      items: [],
    },
    height: '100%',
  })

  function applyI18n() {
    searchFormConfig.fields = [
      {
        field: 'serverName',
        label: t('search.serverName'),
        type: 'input',
        placeholder: t('search.serverNamePlaceholder'),
        span: 6,
        clearable: true,
      },
      {
        field: 'serverStatus',
        label: t('search.serverStatus'),
        type: 'select',
        placeholder: t('search.serverStatusPlaceholder'),
        span: 6,
        clearable: true,
        options: [
          { label: t('search.all'), value: '' },
          { label: t('options.status.running'), value: 'running' },
          { label: t('options.status.stopped'), value: 'stopped' },
          { label: t('options.status.error'), value: 'error' },
        ],
      },
      {
        field: 'controlAddress',
        label: t('search.controlAddress'),
        type: 'input',
        placeholder: t('search.controlAddressPlaceholder'),
        span: 6,
        clearable: true,
      },
      {
        field: 'activeFlag',
        label: t('search.activeFlag'),
        type: 'select',
        placeholder: t('search.activeFlagPlaceholder'),
        span: 6,
        clearable: true,
        options: [
          { label: t('search.all'), value: '' },
          { label: t('options.active.yes'), value: 'Y' },
          { label: t('options.active.no'), value: 'N' },
        ],
      },
    ]
    searchFormConfig.toolbarButtons = [
      {
        key: 'add',
        label: t('actions.create'),
        icon: 'AddOutline',
        type: 'primary',
        tooltip: t('actions.createTooltip'),
      },
      {
        key: 'edit',
        label: t('actions.edit'),
        icon: 'CreateOutline',
        tooltip: t('actions.editTooltip'),
      },
      {
        key: 'delete',
        label: t('actions.delete'),
        icon: 'TrashOutline',
        type: 'error',
        tooltip: t('actions.deleteTooltip'),
      },
    ]

    formTabs[0].label = t('dialog.basicConfig')
    formTabs[1].label = t('dialog.networkConfig')
    formTabs[2].label = t('dialog.securityConfig')
    formTabs[3].label = t('dialog.advancedConfig')
    formTabs[4].label = t('dialog.otherInfo')

    gridConfig.columns = [
      {
        key: 'serverName',
        title: t('table.serverName'),
        width: 180,
        sortable: true,
        ellipsis: true,
        render: (row) =>
          h(
            'span',
            { class: row.serverStatus === 'running' ? 'text-success font-bold' : 'text-default' },
            row.serverName,
          ),
      },
      {
        key: 'controlAddress',
        title: t('table.controlAddress'),
        width: 140,
        ellipsis: true,
        formatter: (_value, row) => `${row.controlAddress}:${row.controlPort}`,
      },
      {
        key: 'dashboardPort',
        title: t('table.dashboardPort'),
        width: 90,
        align: 'center',
        formatter: (value) => (typeof value === 'number' ? String(value) : '-'),
      },
      {
        key: 'serverStatus',
        title: t('table.status'),
        width: 90,
        align: 'center',
        render: (row) =>
          h(
            RsTag,
            { variant: getServerStatusVariant(row.serverStatus), size: 'sm' },
            () => getServerStatusText(row.serverStatus),
          ),
      },
      {
        key: 'vhostHttpPort',
        title: t('table.httpPort'),
        width: 90,
        align: 'center',
        formatter: (value) => (typeof value === 'number' ? String(value) : '-'),
      },
      {
        key: 'vhostHttpsPort',
        title: t('table.httpsPort'),
        width: 100,
        align: 'center',
        formatter: (value) => (typeof value === 'number' ? String(value) : '-'),
      },
      {
        key: 'maxClients',
        title: t('table.maxClients'),
        width: 100,
        align: 'center',
        render: (row) => h('span', { class: 'text-primary font-bold' }, row.maxClients || '-'),
      },
      {
        key: 'tokenAuth',
        title: t('table.tokenAuth'),
        width: 90,
        align: 'center',
        render: (row) =>
          h(
            RsTag,
            { variant: row.tokenAuth === 'Y' ? 'success' : 'default', size: 'sm' },
            () => (row.tokenAuth === 'Y' ? t('options.auth.enabled') : t('options.auth.disabled')),
          ),
      },
      {
        key: 'tlsEnable',
        title: t('table.tls'),
        width: 70,
        align: 'center',
        render: (row) =>
          h(
            RsTag,
            { variant: row.tlsEnable === 'Y' ? 'success' : 'default', size: 'sm' },
            () => (row.tlsEnable === 'Y' ? t('options.auth.enabled') : t('options.auth.disabled')),
          ),
      },
      {
        key: 'heartbeatInterval',
        title: t('table.heartbeatInterval'),
        width: 110,
        align: 'center',
        formatter: (value) => (typeof value === 'number' ? `${value}s` : '-'),
      },
      {
        key: 'heartbeatTimeout',
        title: t('table.heartbeatTimeout'),
        width: 110,
        align: 'center',
        formatter: (value) => (typeof value === 'number' ? `${value}s` : '-'),
      },
      {
        key: 'startTime',
        title: t('table.startTime'),
        width: 180,
        sortable: true,
        ellipsis: true,
        formatter: (value) => (value ? formatDate(value as string, 'YYYY-MM-DD HH:mm:ss') : '-'),
      },
      {
        key: 'addTime',
        title: t('table.createTime'),
        width: 180,
        sortable: true,
        ellipsis: true,
        formatter: (value) => (value ? formatDate(value as string, 'YYYY-MM-DD HH:mm:ss') : '-'),
      },
      {
        key: 'addWho',
        title: t('table.createBy'),
        width: 100,
        ellipsis: true,
      },
      {
        key: 'activeFlag',
        title: t('table.activeFlag'),
        width: 100,
        align: 'center',
        render: (row) =>
          h(
            RsTag,
            { variant: row.activeFlag === 'Y' ? 'success' : 'default', size: 'sm' },
            () => (row.activeFlag === 'Y' ? t('options.active.yes') : t('options.active.no')),
          ),
      },
    ]
    gridConfig.menuConfig = {
      enabled: true,
      items: [
        { key: 'view', label: t('actions.viewDetail'), icon: 'eye' },
        { key: 'edit', label: t('actions.edit'), icon: 'pencil' },
        { key: 'delete', label: t('actions.delete'), icon: 'trash-2', danger: true },
        { key: 'start', label: t('actions.startServer'), icon: 'play' },
        { key: 'stop', label: t('actions.stopServer'), icon: 'square' },
        { key: 'restart', label: t('actions.restartServer'), icon: 'refresh-cw' },
      ],
    }
  }

  watch(locale, applyI18n, { immediate: true })

  // ============= 辅助方法 =============

  /**
   * 重置分页
   */
  const resetPagination = () => {
    pageInfo.value = undefined
  }

  /**
   * 更新分页信息（接收后端 PageInfoObj）
   */
  const updatePagination = (newPageInfo: Partial<PageInfoObj>) => {
    if (!pageInfo.value) {
      pageInfo.value = newPageInfo as PageInfoObj
    } else {
      Object.assign(pageInfo.value, newPageInfo)
    }
  }

  /**
   * 设置隧道服务器列表
   */
  const setTunnelServerList = (list: TunnelServer[]) => {
    tunnelServerList.value = list
  }

  /**
   * 清空隧道服务器列表
   */
  const clearTunnelServerList = () => {
    tunnelServerList.value = []
  }

  /**
   * 添加隧道服务器到列表
   */
  const addTunnelServerToList = (server: TunnelServer) => {
    tunnelServerList.value.unshift(server)
  }

  /**
   * 更新列表中的隧道服务器
   */
  const updateTunnelServerInList = (
    tunnelServerId: string,
    tenantId: string,
    updatedServer: Partial<TunnelServer>
  ) => {
    const index = tunnelServerList.value.findIndex(
      (s) => s.tunnelServerId === tunnelServerId && s.tenantId === tenantId
    )
    if (index !== -1) {
      Object.assign(tunnelServerList.value[index], updatedServer)
    }
  }

  /**
   * 从列表中删除隧道服务器
   */
  const removeTunnelServerFromList = (tunnelServerId: string, tenantId: string) => {
    const index = tunnelServerList.value.findIndex(
      (s) => s.tunnelServerId === tunnelServerId && s.tenantId === tenantId
    )
    if (index !== -1) {
      tunnelServerList.value.splice(index, 1)
    }
  }

  return {
    // 基本信息
    moduleId,

    // 数据状态
    loading,
    tunnelServerList,
    pageInfo,

    // 配置
    searchFormConfig,
    formTabs,
    formFields,
    gridConfig,

    // 方法
    resetPagination,
    updatePagination,
    setTunnelServerList,
    clearTunnelServerList,
    addTunnelServerToList,
    updateTunnelServerInList,
    removeTunnelServerFromList,
  }
}

/**
 * Model 返回类型
 */
export type TunnelServerModel = ReturnType<typeof useTunnelServerModel>

