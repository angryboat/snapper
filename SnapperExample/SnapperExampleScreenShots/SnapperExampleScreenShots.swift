//
//  SnapperExampleScreenShots.swift
//  SnapperExampleScreenShots
//
//  Created by Maddie Schipper on 9/19/25.
//

import XCTest

@MainActor
final class SnapperExampleScreenShots: XCTestCase {
    let app: XCUIApplication = {
        let app = XCUIApplication()
        
        return app
    }()
    
    override func setUp() async throws {
        try await super.setUp()
        
        self.continueAfterFailure = false
        
        app.launch()
    }
    
    func testScreenShot() async throws {
        let screenshot = app.screenshot()
        
        try await uploadScreenshot(name: "testing", screenshot.pngRepresentation)
    }
}

func uploadScreenshot(name: String, _ screenshot: Data) async throws {
    guard let endpointString = ProcessInfo.processInfo.environment["SNAPPER_ENDPOINT"] else {
        throw XCTSkip("No SNAPPER_ENDPOINT environment variable set.")
    }
    guard let endpoint = URL(string: endpointString) else {
        fatalError("Invalid SNAPPER_ENDPOINT \(endpointString)")
    }
    
    var filename = "\(name).png"
    if let filePrefix = ProcessInfo.processInfo.environment["SNAPPER_PREFIX"] {
        filename = "\(filePrefix)_\(filename)"
    }
    
    var request = URLRequest(url: endpoint)
    request.addValue("attachment; filename=\"\(filename)\"", forHTTPHeaderField: "Content-Disposition")
    request.httpMethod = "POST"
    let (data, urlResponse) = try await URLSession.shared.upload(for: request, from: screenshot)
    guard let httpResponse = urlResponse as? HTTPURLResponse else {
        fatalError("Expected HTTPURLResponse")
    }
    
    if httpResponse.statusCode == 201 {
        return
    }
    
    let str = String(data: data, encoding: .utf8) ?? "<binary>"
    print("---------------------------------------------")
    print(str)
    XCTFail("HTTP Response: \(httpResponse.statusCode)")
}
