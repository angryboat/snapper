//
//  ContentView.swift
//  SnapperExample
//
//  Created by Maddie Schipper on 9/19/25.
//

import SwiftUI

struct ContentView: View {
    var body: some View {
        VStack {
            Image(systemName: "globe")
                .imageScale(.large)
                .foregroundStyle(.tint)
            Text("Hello, world!")
            Text(Date.now, format: .dateTime)
        }
        .padding()
    }
}

#Preview {
    ContentView()
}
