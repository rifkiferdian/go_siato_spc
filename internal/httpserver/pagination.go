package httpserver

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

type pageLink struct {
	Number int
	URL    string
	Active bool
}

type paginationView struct {
	CurrentPage, TotalPages, Offset int
	PageLinks                       []pageLink
	PreviousURL, NextURL            string
}

func newPagination(c *gin.Context, total, pageSize int, path string) paginationView {
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 {
		page = 1
	}
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages > 0 && page > totalPages {
		page = totalPages
	}
	result := paginationView{CurrentPage: page, TotalPages: totalPages, Offset: (page - 1) * pageSize}
	pageURL := func(number int) string {
		values := c.Request.URL.Query()
		values.Set("page", strconv.Itoa(number))
		return path + "?" + values.Encode()
	}
	startPage, endPage := page-2, page+2
	if startPage < 1 {
		startPage = 1
	}
	if endPage > totalPages {
		endPage = totalPages
	}
	for number := startPage; number <= endPage; number++ {
		result.PageLinks = append(result.PageLinks, pageLink{Number: number, URL: pageURL(number), Active: number == page})
	}
	if page > 1 {
		result.PreviousURL = pageURL(page - 1)
	}
	if page < totalPages {
		result.NextURL = pageURL(page + 1)
	}
	return result
}

func applyPagination(data gin.H, pagination paginationView, filteredTotal int) {
	data["FilteredTotal"] = filteredTotal
	data["CurrentPage"] = pagination.CurrentPage
	data["TotalPages"] = pagination.TotalPages
	data["PageLinks"] = pagination.PageLinks
	data["PreviousURL"] = pagination.PreviousURL
	data["NextURL"] = pagination.NextURL
	data["PageStart"] = pagination.Offset + 1
}
