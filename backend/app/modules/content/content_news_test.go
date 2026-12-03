package content_test

import (
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestNewsCategoriesAudienceAndFilters(t *testing.T) {
	a := login(t)
	// categories: create, duplicate, patch, validation, delete
	name := "Cat " + testkit.Unique()
	c := api(t, "POST", "/admin/news/categories", a.hr.Access, map[string]any{"name": name})
	require.Equal(t, 201, c.Status, string(c.Body))
	cid := idOf(c)
	require.Equal(t, 409, api(t, "POST", "/admin/news/categories", a.hr.Access, map[string]any{"name": name}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/news/categories", a.hr.Access, map[string]any{"name": "  "}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/news/categories", a.hr.Access, map[string]any{"name": "ok", "key": "Bad Key!"}).Status)
	require.Equal(t, 403, api(t, "POST", "/admin/news/categories", a.emp.Access, map[string]any{"name": "x"}).Status)
	p := api(t, "PATCH", "/admin/news/categories/"+cid, a.hr.Access, map[string]any{"name": name + " renamed"})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, 404, api(t, "PATCH", "/admin/news/categories/"+cid, a.acme.Access, map[string]any{"name": "x"}).Status)
	emp := api(t, "GET", "/news/categories", a.emp.Access, nil)
	require.Equal(t, 200, emp.Status, string(emp.Body))
	require.True(t, contains(emp.List(), cid))
	require.GreaterOrEqual(t, len(emp.List()), 7, "seeded categories")

	// a post in the category, addressed to another entity only
	tundeEmp := employeeOf(t, tenant, "tunde.bello@cray.test")
	ent, _ := entityOf(t, tenant, tundeEmp)
	other := otherEntity(t, ent)
	title := "Targeted " + testkit.Unique()
	n := api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": title, "summary": "s", "body": "word " + title, "status": "published", "category_id": cid,
		"audience": map[string]any{"entity_ids": []string{other.String()}}, "notify": true})
	require.Equal(t, 201, n.Status, string(n.Body))
	nid := idOf(n)
	require.Equal(t, name+" renamed", n.Data()["category"])
	// tunde is not in the audience: not in the feed, the list, search, and a direct read is a 404
	require.False(t, contains(api(t, "GET", "/news?limit=100", a.emp.Access, nil).List(), nid))
	require.False(t, contains(api(t, "GET", "/feed?limit=100", a.emp.Access, nil).List(), nid))
	require.Equal(t, 404, api(t, "GET", "/news/"+nid, a.emp.Access, nil).Status)
	require.NotContains(t, string(api(t, "GET", "/search?q="+url.QueryEscape(title), a.emp.Access, nil).Body), nid)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+nid+"/react", a.emp.Access, map[string]any{}).Status, "cannot react to what you cannot see")
	// widen the audience to tunde's entity
	require.Equal(t, 200, api(t, "PATCH", "/admin/news/"+nid, a.hr.Access, map[string]any{"audience": map[string]any{"entity_ids": []string{other.String(), ent.String()}}}).Status)
	require.Equal(t, 200, api(t, "GET", "/news/"+nid, a.emp.Access, nil).Status)
	require.True(t, contains(api(t, "GET", "/news?limit=100", a.emp.Access, nil).List(), nid))
	// filters
	byCat := api(t, "GET", "/news?category="+cid, a.emp.Access, nil)
	require.Equal(t, 200, byCat.Status, string(byCat.Body))
	require.Equal(t, []string{nid}, ids(byCat.List()))
	byKey := api(t, "GET", "/news?category="+c.Data()["key"].(string), a.emp.Access, nil)
	require.Equal(t, []string{nid}, ids(byKey.List()))
	require.Equal(t, []string{nid}, ids(api(t, "GET", "/news?q="+url.QueryEscape(title[:12])+"&limit=5", a.emp.Access, nil).List()))
	require.Empty(t, api(t, "GET", "/news?q=%25%5F%5C", a.emp.Access, nil).List(), "wildcards in q are literals")
	require.Equal(t, 422, api(t, "GET", "/news?cursor=!!", a.emp.Access, nil).Status)
	// invalid category / audience
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "x", "category_id": uuid.NewString()}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "x", "category_id": "nope"}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "x", "audience": map[string]any{"entity_ids": []string{"nope"}}}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "x", "audience": map[string]any{"entity_ids": []string{uuid.NewString()}}}).Status, "unknown entity")
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "nul\x00byte"}).Status)
	// category in use is detached on delete, not an error
	require.Equal(t, 204, api(t, "DELETE", "/admin/news/categories/"+cid, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/admin/news/categories/"+cid, a.hr.Access, nil).Status)
	g := api(t, "GET", "/admin/news/"+nid, a.hr.Access, nil)
	require.Equal(t, 200, g.Status)
	require.Nil(t, g.Data()["category_id"])
	require.True(t, auditHas(t, "content.news.create", nid))
	// the notification went to the audience
	require.Positive(t, notificationCount(t, "news.published", "News: "+title))
	// admin list of an employee-only route is forbidden; 401 without a token
	require.Equal(t, 403, api(t, "GET", "/admin/news", a.emp.Access, nil).Status)
	require.Equal(t, 401, api(t, "GET", "/news", "", nil).Status)
	require.Equal(t, 401, api(t, "GET", "/admin/news/categories", "", nil).Status)
}

func TestNewsDeleteRemovesSocialData(t *testing.T) {
	a := login(t)
	n := api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "Social " + testkit.Unique(), "status": "published"})
	nid := idOf(n)
	require.Equal(t, 200, api(t, "POST", "/feed/posts/"+nid+"/react", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 201, api(t, "POST", "/feed/posts/"+nid+"/comment", a.emp.Access, map[string]any{"body": "nice"}).Status)
	g := api(t, "GET", "/news/"+nid, a.emp.Access, nil)
	require.EqualValues(t, 1, g.Data()["reaction_count"])
	require.EqualValues(t, 1, g.Data()["comment_count"])
	require.Equal(t, 204, api(t, "DELETE", "/admin/news/"+nid, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+nid+"/react", a.emp.Access, map[string]any{}).Status)
}

func TestNewsPatchValidation(t *testing.T) {
	a := login(t)
	n := api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "Patch " + testkit.Unique(), "status": "draft"})
	id := idOf(n)
	require.Equal(t, 422, api(t, "PATCH", "/admin/news/"+id, a.hr.Access, map[string]any{"title": " "}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/news/"+id, a.hr.Access, map[string]any{"status": "weird"}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/news/"+id, a.hr.Access, map[string]any{"id": uuid.NewString()}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/news/"+id, a.hr.Access, map[string]any{"category_id": uuid.NewString()}).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/news/"+uuid.NewString(), a.hr.Access, map[string]any{"title": "x"}).Status)
	ok := api(t, "PATCH", "/admin/news/"+id, a.hr.Access, map[string]any{"category_id": "", "body": "a b c d e f g h", "pinned": false})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	require.EqualValues(t, 1, ok.Data()["read_minutes"])
	require.Equal(t, 422, api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": "x", "body": string(make([]byte, 60000))}).Status)
}
