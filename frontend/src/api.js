import {API_BASE} from './constants';
import {getAiGraphApiBase, getFlaskApiBase} from './config';

const AUTH_TOKEN_KEY = 'promptflow_auth_token';

// 封装 fetch JSON
export async function fetchJson(url, options = {}) {
    const res = await fetch(url, options);
    if (!res.ok) {
        const errMsg = await parseErrorResponse(res);
        throw new Error(errMsg);
    }
    return res.json();
}

export function getStoredAuthToken() {
    return localStorage.getItem(AUTH_TOKEN_KEY) || '';
}

export function setAuthToken(token) {
    if (!token) {
        localStorage.removeItem(AUTH_TOKEN_KEY);
        return;
    }
    localStorage.setItem(AUTH_TOKEN_KEY, token);
}

export function clearAuthToken() {
    localStorage.removeItem(AUTH_TOKEN_KEY);
}

async function parseErrorResponse(res) {
    const contentType = res.headers.get('content-type') || '';

    if (contentType.includes('application/json')) {
        const err = await res.json().catch(() => ({}));
        return err.error || err.message || res.statusText || 'Request failed';
    }

    const text = await res.text().catch(() => '');
    const normalizedText = text
        .replace(/<[^>]+>/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();

    if (/Cannot\s+(GET|POST|PUT|DELETE|PATCH)\s+/i.test(normalizedText)) {
        return '接口不存在，请确认服务端已重启并已加载最新认证接口';
    }

    return normalizedText || res.statusText || 'Request failed';
}

async function request(path, options = {}, retries = 3) {
    const token = getStoredAuthToken();
    // 仅对幂等的 GET 请求自动重试；POST/PUT/DELETE 重试可能导致重复创建等副作用
    const method = (options.method || 'GET').toUpperCase();
    const retryable = method === 'GET';

    for (let attempt = 1; attempt <= retries; attempt++) {
        try {
            const res = await fetch(`${API_BASE}${path}`, {
                headers: {
                    'Content-Type': 'application/json',
                    ...(token ? {Authorization: `Bearer ${token}`} : {}),
                    ...options.headers,
                },
                ...options,
                body: options.body ? JSON.stringify(options.body) : undefined,
            });

            if (!res.ok) {
                const errMsg = await parseErrorResponse(res);
                throw new Error(errMsg);
            }

            return res.json();
        } catch (error) {
            // 主动取消（如搜索框连续输入时丢弃过期请求）不重试，否则会白白占用服务端连接。
            if (error?.name === 'AbortError') {
                throw error;
            }
            if (attempt === retries || !retryable) {
                throw error;
            }
            console.warn(`[RETRY] 请求失败 (尝试 ${attempt}/${retries}):`, error.message);
            await new Promise(resolve => setTimeout(resolve, attempt * 100));
        }
    }
}

export async function streamChat({messages = [], model = '', onMessage, onError, signal}) {
    const res = await fetch('http://127.0.0.1:8000/chat', {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({messages, model: model || undefined}),
        signal,
    });

    if (!res.ok) {
        throw new Error(await parseErrorResponse(res));
    }

    if (!res.body) {
        throw new Error('服务端未返回可读取的数据流');
    }

    const reader = res.body.getReader();
    const decoder = new TextDecoder('utf-8');
    let buffer = '';

    const normalizeChunkPayload = (parsed) => {
        const choice = parsed?.choices?.[0] || {};
        const delta = choice?.delta || parsed?.delta || {};
        const message = choice?.message || parsed?.message || {};
        const thought = parsed?.thought
            || delta?.reasoning_content
            || delta?.reasoning
            || message?.reasoning_content
            || message?.reasoning
            || '';
        const content = parsed?.content
            || delta?.content
            || message?.content
            || parsed?.text
            || '';

        if (parsed?.error) {
            return {error: parsed.error};
        }

        return {
            thought: typeof thought === 'string' ? thought : '',
            content: typeof content === 'string' ? content : '',
        };
    };

    const emitPayload = (payload) => {
        if (!payload) {
            return false;
        }

        if (payload === '[DONE]') {
            return true;
        }

        if (typeof payload === 'string') {
            const text = payload.trim();
            if (!text) {
                return false;
            }

            if (text === '[DONE]') {
                return true;
            }

            try {
                return emitPayload(JSON.parse(text));
            } catch (error) {
                if (onMessage) {
                    onMessage({content: text, thought: ''});
                }
                return false;
            }
        }

        const normalized = normalizeChunkPayload(payload);
        if (normalized?.error) {
            if (onError) {
                onError(normalized.error);
            }
            return false;
        }

        if ((normalized?.content || normalized?.thought) && onMessage) {
            onMessage(normalized);
        }

        return false;
    };

    const emitBlock = (block) => {
        const text = String(block || '').trim();
        if (!text) {
            return false;
        }

        const dataLines = text
            .split(/\r?\n/)
            .filter((line) => line.startsWith('data:'))
            .map((line) => line.replace(/^data:\s?/, ''));

        if (dataLines.length) {
            for (const line of dataLines) {
                if (emitPayload(line)) {
                    return true;
                }
            }
            return false;
        }

        return emitPayload(text);
    };

    while (true) {
        const {value, done} = await reader.read();
        buffer += decoder.decode(value || new Uint8Array(), {stream: !done});

        const segments = buffer.split(/\r?\n\r?\n/);
        buffer = segments.pop() || '';

        for (const block of segments) {
            if (emitBlock(block)) {
                return;
            }
        }

        if (done) {
            if (buffer.trim()) {
                emitBlock(buffer.trim());
            }
            return;
        }
    }
}

// 模型「文件」类型字段：上传走 multipart，不能复用 request()（它会强制 JSON）。
export async function uploadModelFieldFile({modelDefinitionId, fieldName, file}) {
    const token = getStoredAuthToken();
    const form = new FormData();
    form.append('model_definition_id', modelDefinitionId);
    form.append('field_name', fieldName);
    form.append('file', file, file.name);
    const res = await fetch(`${API_BASE}/model-files/upload`, {
        method: 'POST',
        headers: token ? {Authorization: `Bearer ${token}`} : {},
        body: form,
    });
    if (!res.ok) {
        throw new Error(await parseErrorResponse(res));
    }
    return res.json();
}

export async function downloadModelFieldFile(fileId, fileName = '') {
    const token = getStoredAuthToken();
    const res = await fetch(`${API_BASE}/model-files/${encodeURIComponent(fileId)}`, {
        headers: token ? {Authorization: `Bearer ${token}`} : {},
    });
    if (!res.ok) {
        throw new Error(await parseErrorResponse(res));
    }
    const blob = await res.blob();
    let name = fileName;
    if (!name) {
        const disposition = res.headers.get('content-disposition') || '';
        const match = /filename\*?=(?:UTF-8'')?["']?([^"';]+)/i.exec(disposition);
        if (match) {
            try {
                name = decodeURIComponent(match[1]);
            } catch {
                name = match[1];
            }
        }
    }
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = name || 'download';
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 0);
}

// exportScriptsZip 将选中的工具导出为 zip（含脚本、参数、依赖包）并触发浏览器下载。
export async function exportScriptsZip(ids) {
    const token = getStoredAuthToken();
    const res = await fetch(`${API_BASE}/scripts/export`, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            ...(token ? {Authorization: `Bearer ${token}`} : {}),
        },
        body: JSON.stringify({ids}),
    });
    if (!res.ok) {
        throw new Error(await parseErrorResponse(res));
    }
    const blob = await res.blob();
    let name = 'scripts-export.zip';
    const disposition = res.headers.get('content-disposition') || '';
    const match = /filename\*?=(?:UTF-8'')?["']?([^"';]+)/i.exec(disposition);
    if (match) {
        try {
            name = decodeURIComponent(match[1]);
        } catch {
            name = match[1];
        }
    }
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = name;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 0);
}

// importScriptsZip 上传工具导出 zip 包，服务端创建工具并恢复参数与依赖包。
// file 为 File/Blob 对象，不能用 request()（它会 JSON.stringify body）。
export async function importScriptsZip(file) {
    const token = getStoredAuthToken();
    const form = new FormData();
    form.append('file', file);
    const res = await fetch(`${API_BASE}/scripts/import`, {
        method: 'POST',
        headers: token ? {Authorization: `Bearer ${token}`} : {},
        body: form,
    });
    if (!res.ok) {
        throw new Error(await parseErrorResponse(res));
    }
    return res.json();
}

export const api = {
    register: (data) => request('/auth/register', {method: 'POST', body: data}),
    login: (data) => request('/auth/login', {method: 'POST', body: data}),
    arkLogin: (data) => request('/auth/ark/login', {method: 'POST', body: data}),
    getMe: () => request('/auth/me'),
    setMeNavStyle: (style) => request('/auth/me/nav-style', {method: 'PUT', body: {style}}),
    logout: () => request('/auth/logout', {method: 'POST'}),
    listWorkflows: () => request('/workflows').then(r => (r ? (r.items || r) : [])),
    getWorkflow: (id) => request(`/workflows/${id}`),
    createWorkflow: (data) => request('/workflows', {method: 'POST', body: data}),
    updateWorkflow: (id, data) => request(`/workflows/${id}`, {method: 'PUT', body: data}),
    deleteWorkflow: (id) => request(`/workflows/${id}`, {method: 'DELETE'}),
    getExecutions: (id) => request(`/workflows/${id}/executions`).then(r => (r ? (r.items || r) : [])),
    getExecution: (workflowId, execId) => request(`/workflows/${workflowId}/executions/${execId}`),
    listOrchWorkflows: () => request('/orchestration/workflows').then(r => (r ? (r.items || r) : [])),
    getOrchWorkflow: (id) => request(`/orchestration/workflows/${id}`),
    createOrchWorkflow: (data) => request('/orchestration/workflows', {method: 'POST', body: data}),
    updateOrchWorkflow: (id, data) => request(`/orchestration/workflows/${id}`, {method: 'PUT', body: data}),
    deleteOrchWorkflow: (id) => request(`/orchestration/workflows/${id}`, {method: 'DELETE'}),
    executeOrchWorkflow: (id) => request(`/orchestration/workflows/${id}/executions`, {method: 'POST'}),
    listOrchExecutions: (id) => request(`/orchestration/workflows/${id}/executions`).then(r => (r ? (r.items || r) : [])),
    getOrchExecution: (execId) => request(`/orchestration/executions/${execId}`),
    listTasks: () => request('/tasks').then(r => (r ? (r.items || r) : [])),
    createTask: (data) => request('/tasks', {method: 'POST', body: data}),
    updateTask: (id, data) => request(`/tasks/${id}`, {method: 'PUT', body: data}),
    deleteTask: (id) => request(`/tasks/${id}`, {method: 'DELETE'}),
    runTask: (id) => request(`/tasks/${id}/executions`, {method: 'POST'}),
    listAllTaskExecutions: (page = 1, pageSize = 5, keyword = '') => request(`/tasks/all-executions?page=${page}&page_size=${pageSize}${keyword ? '&keyword=' + encodeURIComponent(keyword) : ''}`),
    getTaskExecution: (execId) => request(`/task-executions/${execId}`),
    batchDeleteTaskExecutions: (ids) => request('/task-executions/batch-delete', {method: 'POST', body: {ids}}),
    listRunningExecutions: () => request('/tasks/running-executions'),
    homeSearch: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/home${qs}`);
    },
    listModels: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/models${qs}`);
    },
    getModel: (id) => request(`/models/${id}`),
    createModel: (data) => request('/models', {method: 'POST', body: data}),
    copyModel: (id, data) => request(`/models/${id}/copy`, {method: 'POST', body: data}),
    updateModel: (id, data) => request(`/models/${id}`, {method: 'PUT', body: data}),
    deleteModel: (id) => request(`/models/${id}`, {method: 'DELETE'}),
    // 双向解除关联关系：先不带 confirmed 取影响面预览，用户确认后再带 confirmed: true 执行
    detachModelRelationField: (id, data) => request(`/models/${id}/relation-fields/detach`, {method: 'POST', body: data}),
    getModelCategoryOrder: () => request('/graph/idc/settings/model_category_order').then(r => r?.value || []).catch(() => []),
    saveModelCategoryOrder: (order) => request('/graph/idc/settings/model_category_order', {method: 'PUT', body: {value: order}}),
    getSetting: (key) => request(`/graph/idc/settings/${key}`).then(r => r?.value).catch(() => null),
    saveSetting: (key, value) => request(`/graph/idc/settings/${key}`, {method: 'PUT', body: {value}}),
    listModelInstanceModels: async (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        const r = await request(`/model-instances/meta/model-definitions${qs}`);
        if (!r) return [];
        if (Array.isArray(r)) return r;
        let items = Array.isArray(r.items) ? [...r.items] : [];
        // 单页上限 1000，调用方传了更大的 per_page 时按 pages 补齐，保持「取全量」语义
        const pages = Number(r.pages) || 1;
        if (pages > 1) {
            const rest = await Promise.all(
                Array.from({length: pages - 1}, (_, i) =>
                    request(`/model-instances/meta/model-definitions?${new URLSearchParams([...(params ? Object.entries(params).filter(([k]) => k !== 'page') : []), ['page', String(i + 2)]])}`)
                        .then(x => (x && Array.isArray(x.items)) ? x.items : [])
                        .catch(() => [])
                )
            );
            rest.forEach(list => items.push(...list));
        }
        return items;
    },
    listModelInstanceRelationOptions: (modelDefinitionId, sourceModelId, sourceFieldName, excludeInstanceId, displayField) => {
        const params = new URLSearchParams({model_definition_id: modelDefinitionId});
        if (sourceModelId) params.set('source_model_id', sourceModelId);
        if (sourceFieldName) params.set('source_field_name', sourceFieldName);
        if (excludeInstanceId) params.set('exclude_instance_id', excludeInstanceId);
        if (displayField) params.set('display_field', displayField);
        return request(`/model-instances/meta/relation-options?${params.toString()}`);
    },
    getInverseRelations: (instanceId) => {
        return request(`/model-instances/${instanceId}/inverse-relations`);
    },
    // 按设备实例取关联端口实例（自动识别交换机/防火墙端口模型与关联方向）
    getRelatedPorts: (instanceId) => {
        return request(`/model-instances/${instanceId}/related-ports`).then(r => r || {ports: [], models: {}});
    },
    getInstanceFieldAlerts: (instanceId) => {
        return request(`/model-instances/${instanceId}/field-alerts`).then(r => r || {items: []});
    },
    getInstanceChanges: (instanceId, page = 1, perPage = 50, excludeCascade = false) => {
        return request(`/model-instances/${instanceId}/changes?page=${page}&per_page=${perPage}${excludeCascade ? '&exclude_cascade=1' : ''}`).then(r => r || {items: [], total: 0});
    },
    listModelInstanceChanges: ({model_definition_id = '', action = '', source = '', exclude_cascade = false, days = 0, before = '', keyword = '', page = 1, per_page = 20} = {}) => {
        const params = new URLSearchParams({page, per_page});
        if (model_definition_id) params.set('model_definition_id', model_definition_id);
        if (action) params.set('action', action);
        if (source) params.set('source', source);
        if (exclude_cascade) params.set('exclude_cascade', '1');
        if (days > 0) params.set('days', String(days));
        if (before) params.set('before', before);
        if (keyword) params.set('keyword', keyword);
        return request(`/model-instance-changes?${params.toString()}`).then(r => r || {items: [], total: 0});
    },
    batchDeleteModelInstanceChanges: (ids) => request('/model-instance-changes/batch-delete', {method: 'POST', body: {ids}}),
    cleanupInstanceChanges: ({source = '', model_definition_id = '', instance_id = '', before = '', days = 0, all = false} = {}) => {
        const params = new URLSearchParams();
        if (source) params.set('source', source);
        if (model_definition_id) params.set('model_definition_id', model_definition_id);
        if (instance_id) params.set('instance_id', instance_id);
        if (before) params.set('before', before);
        if (days > 0) params.set('days', String(days));
        if (all) params.set('all', 'true');
        return request(`/model-instance-changes?${params.toString()}`, {method: 'DELETE'});
    },
    listNotificationConfigs: () => request('/notification-configs').then(r => (r ? (r.items || r) : [])),
    getLinkImpact: (instanceId) => {
        return request(`/model-instances/${instanceId}/link-impact`);
    },
    getModelInstance: (instanceId) => {
        return request(`/model-instances/${instanceId}`);
    },
    listModelInstances: ({model_definition_id, keyword = '', page, per_page, filters = {}, pasteFilters = null, relationMatch = true, signal = null}) => {
        const params = new URLSearchParams({model_definition_id});
        if (keyword) params.set('keyword', keyword);
        if (page) params.set('page', page);
        if (per_page) params.set('per_page', per_page);
        // relationMatch=false：关键字只在本模型内模糊匹配，不扩展到关联模型数据（数据量大时响应更快）
        if (relationMatch === false) params.set('relation_match', '0');
        Object.entries(filters).forEach(([key, value]) => {
            if (value !== '' && value !== null && value !== undefined) {
                params.set(key, value);
            }
        });
        if (pasteFilters && pasteFilters.length > 0) {
            params.set('filters', JSON.stringify(pasteFilters));
        }
        return request(`/model-instances?${params.toString()}`, signal ? {signal} : {});
    },
    createModelInstance: (data) => request('/model-instances', {method: 'POST', body: data}),
    updateModelInstance: (id, data) => request(`/model-instances/${id}`, {method: 'PUT', body: data}),
    uploadModelFieldFile,
    downloadModelFieldFile,
    testDisplayScript: (data) => request('/model-instances/display-script/test', {method: 'POST', body: data}),
    testFieldAlert: (data) => request('/models/test-field-alert', {method: 'POST', body: data}),
    getModelInstanceAlerts: () => request('/model-instances/alerts').then(r => r || {alerts: []}),
    deleteModelInstance: (id) => request(`/model-instances/${id}`, {method: 'DELETE'}),
    batchDeleteModelInstances: (ids) => request('/model-instances/batch-delete', {method: 'DELETE', body: {ids}}),
    batchUpdateModelInstances: ({modelDefinitionId, instanceIds, data}) => request('/model-instances/batch-update', {
        method: 'POST',
        body: {model_definition_id: modelDefinitionId, instance_ids: instanceIds, data}
    }),
    batchUpdateModelStatus: (modelDefinitionId) => request(`/model-instances/batch-update/status?model_definition_id=${encodeURIComponent(modelDefinitionId)}`),
    deleteAllModelInstances: (modelDefinitionId) => request('/model-instances/delete-by-model', {
        method: 'DELETE',
        body: {model_definition_id: modelDefinitionId}
    }),
    // 时效白名单：命中白名单的实例不受模型「时效配置」规则约束
    listValidityWhitelist: (modelDefinitionId) => {
        const params = new URLSearchParams({per_page: 1000});
        if (modelDefinitionId) params.set('model_definition_id', modelDefinitionId);
        return request(`/data-validity/whitelist?${params.toString()}`).then(r => r || {items: [], total: 0});
    },
    addValidityWhitelist: ({modelDefinitionId, instanceIds, reason = ''}) => request('/data-validity/whitelist', {
        method: 'POST',
        body: {model_definition_id: modelDefinitionId, instance_ids: instanceIds, reason}
    }),
    removeValidityWhitelist: (ids) => request('/data-validity/whitelist', {
        method: 'DELETE',
        body: {ids}
    }),
    vcModelDefinitions: (params) => {
        const defaultParams = {per_page: 10000, ...params};
        const qs = '?' + new URLSearchParams(defaultParams).toString();
        return request(`/vc/model-definitions${qs}`).then(r => (r ? (r.items || r) : []));
    },
    vcInstances: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/vc/model-instances${qs}`);
    },
    getVcInstance: (instanceId) => request(`/vc/model-instances/${instanceId}`),
    createVcInstance: (data) => request('/vc/model-instances', {method: 'POST', body: data}),
    updateVcInstance: (id, data) => request(`/vc/model-instances/${id}`, {method: 'PUT', body: data}),
    deleteVcInstance: (id) => request(`/vc/model-instances/${id}`, {method: 'DELETE'}),
    batchDeleteVcInstances: (ids) => request('/vc/model-instances/batch-delete', {method: 'DELETE', body: {ids}}),
    vcRelationOptions: (modelDefinitionId, sourceModelId, sourceFieldName, excludeInstanceId, displayField) => {
        const params = new URLSearchParams({model_definition_id: modelDefinitionId});
        if (sourceModelId) params.set('source_model_id', sourceModelId);
        if (sourceFieldName) params.set('source_field_name', sourceFieldName);
        if (excludeInstanceId) params.set('exclude_instance_id', excludeInstanceId);
        if (displayField) params.set('display_field', displayField);
        return request(`/vc/relation-options?${params.toString()}`);
    },
    getVcInverseRelations: (instanceId) => request(`/vc/model-instances/${instanceId}/inverse-relations`),
    getVcFieldAlerts: (instanceId) => request(`/vc/model-instances/${instanceId}/field-alerts`).then(r => r || {items: []}),
    getVcLinkImpact: (instanceId) => request(`/vc/model-instances/${instanceId}/link-impact`),
    listTopologies: (instanceId) => request(`/model-topologies?instance_id=${instanceId}`).then(r => r?.items || []),
    getTopology: (id) => request(`/model-topologies/${id}`),
    createTopology: (data) => request('/model-topologies', {method: 'POST', body: data}),
    updateTopology: (id, data) => request(`/model-topologies/${id}`, {method: 'PUT', body: data}),
    deleteTopology: (id) => request(`/model-topologies/${id}`, {method: 'DELETE'}),
    exportModelInstances: async ({model_definition_id, keyword = '', filters = {}, pasteFilters = null}) => {
        // 单页上限必须与后端 MaxPerPage（handlers/shared.go）一致：
        // 传超过上限的值不会报错，只会被钳到上限，早前传 5000 时后端退回默认 20，
        // 于是「命中 70 条」实际只导出了第一页 20 条。
        const perPage = 1000;
        let page = 1;
        let allItems = [];
        let total = Infinity;
        while (allItems.length < total) {
            const params = new URLSearchParams({model_definition_id, per_page: String(perPage), page: String(page)});
            if (keyword) params.set('keyword', keyword);
            Object.entries(filters).forEach(([key, value]) => {
                if (value !== '' && value !== null && value !== undefined) {
                    params.set(key, value);
                }
            });
            if (pasteFilters && pasteFilters.length > 0) {
                params.set('filters', JSON.stringify(pasteFilters));
            }
            const result = await request(`/model-instances?${params.toString()}`);
            const items = result.items || [];
            total = result.total || total;
            allItems = allItems.concat(items);
            if (items.length < perPage) break;
            page++;
        }
        // 取到的条数少于命中数时必须让调用方知道，否则导出会在用户不知情的情况下丢数据。
        return {items: allItems, total, fetched: allItems.length, missing: Math.max(0, (total || 0) - allItems.length)};
    },
    batchImportInstances: ({
                               model_definition_id,
                               items,
                               update_by_unique = true
                           }) => request('/model-instances/batch-import', {
        method: 'POST',
        body: {model_definition_id, items, update_by_unique},
    }),
    // 多文件（多模型）模型数据导入：一次请求提交多个模型的数据，跨模型关联统一解析
    batchImportInstancesMulti: ({
                                     groups,
                                     update_by_unique = true
                                 }) => request('/model-instances/batch-import-multi', {
        method: 'POST',
        body: {groups, update_by_unique},
    }),
    streamChat,

    // CMDB助手对话（linxi_chat_messages 表）
    linxiListSessions: () => request('/linxi-chat/sessions').then(r => (r ? (r.items || r) : [])),
    linxiCreateSession: (data) => request('/linxi-chat/sessions', {method: 'POST', body: data}),
    linxiUpdateSession: (id, data) => request(`/linxi-chat/sessions/${id}`, {method: 'PUT', body: data}),
    linxiGetMessages: (sessionId) => request(`/linxi-chat/sessions/${sessionId}/messages`).then(r => (r ? (r.items || r) : [])),
    linxiAddMessage: (sessionId, data) => request(`/linxi-chat/sessions/${sessionId}/messages`, {
        method: 'POST',
        body: data
    }),
    linxiUpdateMessage: (sessionId, msgId, data) => request(`/linxi-chat/sessions/${sessionId}/messages/${msgId}`, {
        method: 'PUT',
        body: data
    }),

    listScripts: async (perPage = 10000, showHidden = false) => {
        const r = await request(`/scripts?page=1&per_page=${perPage}&show_hidden=${showHidden}`);
        if (!r) return [];
        if (Array.isArray(r)) return r;
        let items = Array.isArray(r.items) ? [...r.items] : [];
        // 单页上限 1000，总数超过一页时补拉其余页，保持「取全量」语义
        const pages = Number(r.pages) || 1;
        if (pages > 1) {
            const rest = await Promise.all(
                Array.from({length: pages - 1}, (_, i) => {
                    const p = i + 2;
                    return request(`/scripts?page=${p}&per_page=${perPage}&show_hidden=${showHidden}`)
                        .then(x => (x && Array.isArray(x.items)) ? x.items : [])
                        .catch(() => []);
                })
            );
            rest.forEach(list => items.push(...list));
        }
        return items;
    },
    getScript: (id) => request(`/scripts/${id}`),
    createScript: (data) => request('/scripts', {method: 'POST', body: data}),
    updateScript: (id, data) => request(`/scripts/${id}`, {method: 'PUT', body: data}),
    deleteScript: (id) => request(`/scripts/${id}`, {method: 'DELETE'}),
    listHiddenScripts: async () => {
        const r = await request('/scripts?page=1&per_page=10000&show_hidden=true');
        if (!r) return [];
        if (Array.isArray(r)) return r;
        let items = Array.isArray(r.items) ? [...r.items] : [];
        const pages = Number(r.pages) || 1;
        if (pages > 1) {
            const rest = await Promise.all(
                Array.from({length: pages - 1}, (_, i) =>
                    request(`/scripts?page=${i + 2}&per_page=10000&show_hidden=true`)
                        .then(x => (x && Array.isArray(x.items)) ? x.items : [])
                        .catch(() => [])
                )
            );
            rest.forEach(list => items.push(...list));
        }
        return items;
    },
    aiGenerateScript: (data) => request('/scripts/ai-generate', {method: 'POST', body: data}),
    // 三方依赖上传统一走 utils/resumableUpload 的 8MB 分片通道（uploadScriptDepResumable）：
    // 单请求 POST /scripts/{id}/deps 会被网关按 client_max_body_size 拦成 413，前端不再使用（后端保留该接口兼容旧包）。
    deleteScriptDep: (id, depId) => request(`/scripts/${id}/deps/${depId}`, {method: 'DELETE'}),
    aiGenerateScriptStream: async ({prompt, type, onChunk, onThinking, onThinkingDone, onError, signal}) => {
        const token = getStoredAuthToken();
        try {
            const res = await fetch(`${API_BASE}/scripts/ai-generate`, {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    ...(token ? {Authorization: `Bearer ${token}`} : {}),
                },
                body: JSON.stringify({prompt, type}),
                signal,
            });
            if (!res.ok) {
                const err = await res.json().catch(() => ({error: res.statusText}));
                throw new Error(err.error || '生成失败');
            }
            const reader = res.body.getReader();
            const decoder = new TextDecoder();
            let buffer = '';
            while (true) {
                const {value, done} = await reader.read();
                if (done) break;
                buffer += decoder.decode(value, {stream: true});
                const lines = buffer.split('\n');
                buffer = lines.pop() || '';
                for (const line of lines) {
                    if (!line.startsWith('data: ')) continue;
                    const payload = line.slice(6).trim();
                    if (payload === '[DONE]') return;
                    if (!payload) continue;
                    try {
                        const parsed = JSON.parse(payload);
                        if (parsed.thinking && onThinking) {
                            onThinking(parsed.thinking);
                        } else if (parsed.thinking_done && onThinkingDone) {
                            onThinkingDone();
                        } else if (parsed.content && onChunk) {
                            onChunk(parsed.content);
                        }
                    } catch {
                    }
                }
            }
            if (buffer.startsWith('data: ')) {
                const payload = buffer.slice(6).trim();
                if (payload !== '[DONE]' && payload) {
                    try {
                        const parsed = JSON.parse(payload);
                        if (parsed.thinking && onThinking) {
                            onThinking(parsed.thinking);
                        } else if (parsed.thinking_done && onThinkingDone) {
                            onThinkingDone();
                        } else if (parsed.content && onChunk) {
                            onChunk(parsed.content);
                        }
                    } catch {
                    }
                }
            }
        } catch (err) {
            if (err.name !== 'AbortError' && onError) {
                onError(err.message);
            }
        }
    },

    // 模型消耗统计
    recordModelUsage: (data) => request('/model-usage/record', {method: 'POST', body: data}),
    getModelUsageStats: () => request('/model-usage/stats'),

    // 巡检历史
    listInspectionHistory: (page = 1, pageSize = 5) => request(`/inspection-history?page=${page}&page_size=${pageSize}`),
    batchDeleteInspectionHistory: (ids) => request('/inspection-history/batch-delete', {method: 'POST', body: {ids}}),

    // 巡检中心周期执行记录 (monitor service)
    listInspectionPeriodicRecords: async (page = 1, pageSize = 10) => {
        const {getMonitorApiBase} = await import('./config');
        const base = getMonitorApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/inspection/periodic-records?page=${page}&per_page=${pageSize}`, {headers});
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },
    batchDeleteInspectionPeriodicRecords: (ids) => request('/inspection/periodic-records/batch-delete', {method: 'POST', body: {ids}}),

    // SSH 执行历史（cmdb）
    listSshHistory: (page = 1, pageSize = 10) => request(`/ssh-history?page=${page}&per_page=${pageSize}`),
    batchDeleteSshHistory: (ids) => request('/ssh-history/batch-delete', {method: 'POST', body: {ids}}),

    // CMDB 入库历史（async_jobs）
    listAsyncJobs: (page = 1, pageSize = 10) => request(`/async-jobs?page=${page}&page_size=${pageSize}`),
    batchDeleteAsyncJobs: (ids) => request('/async-jobs/batch-delete', {method: 'POST', body: {ids}}),
    getAsyncJob: (id) => request(`/async-jobs/${id}`),
    getAsyncJobStatus: (id) => request(`/async-jobs/${id}`),

    // 资产发现记录详情 (monitor service)
    listAssetFindRecords: async (id, page = 1, pageSize = 10) => {
        const {getMonitorApiBase} = await import('./config');
        const base = getMonitorApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/inspection/asset-finds/${id}/records?page=${page}&per_page=${pageSize}`, {headers});
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },

    // 资产发现执行历史 (monitor service)
    listAssetDiscoveryRecords: async (page = 1, pageSize = 10) => {
        const {getMonitorApiBase} = await import('./config');
        const base = getMonitorApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/inspection/asset-discovery-records?page=${page}&per_page=${pageSize}`, {headers});
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },
    batchDeleteAssetDiscoveryRecords: (ids) => request('/inspection/asset-discovery-records/batch-delete', {method: 'POST', body: {ids}}),

    // 数据合规性检查
    startComplianceCheck: (modelDefinitionId) => request(`/model-instances/compliance/start?model_definition_id=${modelDefinitionId}`, {method: 'POST'}),
    getLatestComplianceJob: (modelDefinitionId) => request(`/model-instances/compliance/latest?model_definition_id=${modelDefinitionId}`),
    listComplianceJobs: (modelDefinitionId, page = 1, pageSize = 20) => request(`/model-instances/compliance/jobs?model_definition_id=${modelDefinitionId}&page=${page}&page_size=${pageSize}`),
    getComplianceResults: (jobId, page = 1, pageSize = 50, status = '') => request(`/model-instances/compliance/results/${jobId}?page=${page}&page_size=${pageSize}${status ? `&status=${status}` : ''}`),
    updateScriptDebugStatus: (id, debug_status) => request(`/scripts/${id}/debug-status`, {
        method: 'PATCH',
        body: {debug_status}
    }),

    // 工具库调试历史删除（本地 debug_tasks / 远程 remote_debug_tasks / Agent agent_debug_tasks）
    batchDeleteDebugTasks: (ids) => request('/debug-script/history/batch-delete', {method: 'POST', body: {ids}}),
    batchDeleteRemoteDebugTasks: (ids) => request('/remote-debug-tasks/history/batch-delete', {method: 'POST', body: {ids}}),
    batchDeleteAgentDebugTasks: (ids) => request('/agent-debug-tasks/history/batch-delete', {method: 'POST', body: {ids}}),

    // 脚本版本管理（由 Flask 处理，需直接调用 Flask API）
    listScriptVersions: async (scriptId) => {
        const base = getFlaskApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/scripts/${scriptId}/versions`, {headers});
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        return data.items || data || [];
    },
    createScriptVersion: async (scriptId, data) => {
        const base = getFlaskApiBase();
        const token = getStoredAuthToken();
        const headers = {'Content-Type': 'application/json', ...(token ? {Authorization: `Bearer ${token}`} : {})};
        const res = await fetch(`${base}/api/scripts/${scriptId}/versions`, {
            method: 'POST',
            headers,
            body: JSON.stringify(data)
        });
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },
    getScriptVersion: async (scriptId, versionId) => {
        const base = getFlaskApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/scripts/${scriptId}/versions/${versionId}`, {headers});
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },
    deleteScriptVersion: async (scriptId, versionId) => {
        const base = getFlaskApiBase();
        const token = getStoredAuthToken();
        const headers = token ? {Authorization: `Bearer ${token}`} : {};
        const res = await fetch(`${base}/api/scripts/${scriptId}/versions/${versionId}`, {method: 'DELETE', headers});
        if (!res.ok) throw new Error(await res.text());
        return res.json();
    },

    // Password Management API
    listPasswordEntries: () => request('/password-entries'),
    createPasswordEntry: (data) => request('/password-entries', {method: 'POST', body: data}),
    updatePasswordEntry: (id, data) => request(`/password-entries/${id}`, {method: 'PUT', body: data}),
    deletePasswordEntry: (id) => request(`/password-entries/${id}`, {method: 'DELETE'}),

    // Permissions API
    listPermissions: () => request('/permissions'),
    createPermission: (data) => request('/permissions', {method: 'POST', body: data}),
    deletePermission: (id) => request(`/permissions/${id}`, {method: 'DELETE'}),

    listRoles: () => request('/roles'),
    createRole: (data) => request('/roles', {method: 'POST', body: data}),
    updateRole: (id, data) => request(`/roles/${id}`, {method: 'PUT', body: data}),
    deleteRole: (id) => request(`/roles/${id}`, {method: 'DELETE'}),
    getRolePermissions: (id) => request(`/roles/${id}/permissions`),
    assignRolePermissions: (id, permissionIds) => request(`/roles/${id}/permissions`, {
        method: 'POST', body: {permission_ids: permissionIds}
    }),

    listUsers: () => request('/users'),
    getUserRoles: (userId) => request(`/users/${userId}/roles`),
    assignUserRoles: (userId, roleIds) => request(`/users/${userId}/roles`, {
        method: 'POST', body: {role_ids: roleIds}
    }),
    getUserPermissions: (userId) => request(`/users/${userId}/permissions`),

    listUserGroups: () => request('/user-groups'),
    createUserGroup: (data) => request('/user-groups', {method: 'POST', body: data}),
    updateUserGroup: (id, data) => request(`/user-groups/${id}`, {method: 'PUT', body: data}),
    deleteUserGroup: (id) => request(`/user-groups/${id}`, {method: 'DELETE'}),
    getGroupMembers: (id) => request(`/user-groups/${id}/members`),
    addGroupMembers: (id, userIds) => request(`/user-groups/${id}/members`, {
        method: 'POST', body: {user_ids: userIds}
    }),
    removeGroupMember: (groupId, userId) => request(`/user-groups/${groupId}/members/${userId}`, {method: 'DELETE'}),
    getGroupRoles: (id) => request(`/user-groups/${id}/roles`),
    assignGroupRoles: (id, roleIds) => request(`/user-groups/${id}/roles`, {
        method: 'POST', body: {role_ids: roleIds}
    }),

    listResourcePermissions: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/resource-permissions${qs}`);
    },
    createResourcePermission: (data) => request('/resource-permissions', {method: 'POST', body: data}),
    batchCreateResourcePermissions: (data) => request('/resource-permissions/batch', {method: 'POST', body: data}),
    deleteResourcePermission: (id) => request(`/resource-permissions/${id}`, {method: 'DELETE'}),

    // 数据权限策略 (Data Scope Rules)
    listDataScopeRules: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/data-scope-rules${qs}`);
    },
    createDataScopeRule: (data) => request('/data-scope-rules', {method: 'POST', body: data}),
    updateDataScopeRule: (id, data) => request(`/data-scope-rules/${id}`, {method: 'PUT', body: data}),
    deleteDataScopeRule: (id) => request(`/data-scope-rules/${id}`, {method: 'DELETE'}),

    checkPermission: (resourceType, resourceId, permission) =>
        request(`/check-permission?resource_type=${resourceType}&resource_id=${resourceId}&permission=${permission}`),

    // AI图谱 (AI识谱)
    listAIGraphs: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/graphs${qs}`).then(r => (r ? (r.items || r) : []));
    },
    getAIGraph: (id) => request(`/graphs/${id}`),
    createAIGraph: (data) => request('/graphs', {method: 'POST', body: data}),
    updateAIGraph: (id, data) => request(`/graphs/${id}`, {method: 'PUT', body: data}),
    deleteAIGraph: (id) => request(`/graphs/${id}`, {method: 'DELETE'}),
    expandAIGraph: async (graphId, page = 1, perPage = 50) => {
        const base = getAiGraphApiBase();
        const token = getStoredAuthToken();
        const params = new URLSearchParams({graph_id: graphId, page, per_page: perPage});
        const resp = await fetch(`${base}/api/graph/expand?${params}`, {
            headers: {...(token ? {Authorization: `Bearer ${token}`} : {})},
        });
        if (!resp.ok) {
            const err = await resp.json().catch(() => ({}));
            throw new Error(err.error || '展开拓扑失败');
        }
        return resp.json();
    },

    // Agent 管理
    listAgents: () => request('/agents').then(r => r ? (r.agents || r.items || []) : []),
    getAgent: (id) => request(`/agents/${id}`),
    deleteAgent: (id) => request(`/agents/${id}`, {method: 'DELETE'}),
    agentExec: (id, data) => request(`/agents/${id}/exec`, {method: 'POST', body: data}),
    agentHeartbeat: (data) => request('/agents/heartbeat', {method: 'POST', body: data}),
    agentReport: (data) => request('/agents/report', {method: 'POST', body: data}),

    // 入库审批
    listApprovals: (params) => {
        const qs = params ? '?' + new URLSearchParams(params).toString() : '';
        return request(`/model-approvals${qs}`);
    },
    getApproval: (id) => request(`/model-approvals/${id}`),
    updateApproval: (id, data) => request(`/model-approvals/${id}`, {method: 'PUT', body: data}),
    approveInstance: (id) => request(`/model-approvals/${id}/approve`, {method: 'POST'}),
    deleteApproval: (id) => request(`/model-approvals/${id}`, {method: 'DELETE'}),
    batchDeleteApprovals: (ids) => request('/model-approvals/batch-delete', {method: 'POST', body: {ids}}),

    // 用户通知
    listUserNotifications: () => request('/user-notifications'),
    markNotificationRead: (id) => request(`/user-notifications/${id}/read`, {method: 'PUT'}),
    getUnreadNotificationCount: () => request('/user-notifications/unread-count'),
    // 关于平台：后端版本与更新日志
    getSystemAbout: () => request('/system/about'),
    // ---- 意见反馈 ----
    listFeedbacks: (params = {}) => {
        const qs = new URLSearchParams();
        Object.entries(params).forEach(([k, v]) => { if (v !== '' && v != null) qs.append(k, v); });
        const s = qs.toString();
        return request(`/feedback${s ? '?' + s : ''}`);
    },
    deleteFeedback: (id) => request(`/feedback/${id}`, {method: 'DELETE'}),
    updateFeedback: (id, data) => request(`/feedback/${id}`, {method: 'PATCH', body: data}),
    createFeedback: async (formData) => {
        const token = getStoredAuthToken();
        const res = await fetch(`${API_BASE}/feedback`, {
            method: 'POST',
            headers: token ? {Authorization: `Bearer ${token}`} : {},
            body: formData, // do not set Content-Type; browser sets multipart boundary
        });
        if (!res.ok) {
            const e = await res.json().catch(() => ({}));
            throw new Error(e.error || e.message || '提交失败');
        }
        return res.json();
    },
    testFeedbackSend: async (payload = {}) => {
        const token = getStoredAuthToken();
        const res = await fetch(`${API_BASE}/feedback/test-send`, {
            method: 'POST',
            headers: {'Content-Type': 'application/json', ...(token ? {Authorization: `Bearer ${token}`} : {})},
            body: JSON.stringify(payload),
        });
        if (!res.ok) {
            const e = await res.json().catch(() => ({}));
            throw new Error(e.error || e.message || '测试失败');
        }
        return res.json();
    },
};

// =============================================
// 全局 fetch 拦截 — 自动添加 auth header
// =============================================
const origFetch = window.fetch;
window.fetch = async function (...args) {
    const [url, options = {}] = args;
    // 自动添加 Authorization header
    if (typeof url === 'string' && !options.headers?.Authorization) {
        const token = localStorage.getItem('promptflow_auth_token');
        if (token) {
            options.headers = {
                ...options.headers,
                Authorization: `Bearer ${token}`,
            };
        }
    }
    return origFetch(url, options);
};
